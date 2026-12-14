// ipacct-exporter: per-remote-IP traffic counters from nftables, served to Prometheus.
package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func nft(stdin string, args ...string) ([]byte, error) {
	var out, errb bytes.Buffer
	c := exec.Command("nft", args...)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(stdin), &out, &errb
	if err := c.Run(); err != nil {
		return nil, fmt.Errorf("nft: %w: %s", err, errb.String())
	}
	return out.Bytes(), nil
}

// defaultIface reads the default route from /proc/net/route.
func defaultIface() (string, error) {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) > 7 && f[1] == "00000000" && f[7] == "00000000" {
			return f[0], nil
		}
	}
	return "", fmt.Errorf("no default route, set IFACE")
}

// ensureRules creates our own count-only table. Safe to repeat, never blocks traffic.
func ensureRules(dev string) error {
	_, err := nft(fmt.Sprintf(`
add table inet ipacct
add set inet ipacct rx { type ipv4_addr; size 65535; flags dynamic,timeout; timeout 1h; }
add set inet ipacct tx { type ipv4_addr; size 65535; flags dynamic,timeout; timeout 1h; }
add chain inet ipacct pre { type filter hook prerouting priority -150; policy accept; }
add chain inet ipacct post { type filter hook postrouting priority 150; policy accept; }
flush chain inet ipacct pre
flush chain inet ipacct post
add rule inet ipacct pre iifname %q update @rx { ip saddr counter }
add rule inet ipacct post oifname %q update @tx { ip daddr counter }
`, dev, dev), "-f", "-")
	return err
}

type entry struct {
	ip    string
	bytes uint64
}

func readSet(name string) ([]entry, error) {
	out, err := nft("", "-j", "list", "set", "inet", "ipacct", name)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Nftables []struct {
			Set struct {
				Elem []struct {
					Elem struct {
						Val     string
						Counter struct{ Bytes uint64 }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, err
	}
	var res []entry
	for _, item := range doc.Nftables {
		for _, e := range item.Set.Elem {
			res = append(res, entry{e.Elem.Val, e.Elem.Counter.Bytes})
		}
	}
	return res, nil
}

func collect(dev string, top int) (string, error) {
	if err := ensureRules(dev); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, m := range [][2]string{{"rx", "ip_receive_bytes_total"}, {"tx", "ip_transmit_bytes_total"}} {
		list, err := readSet(m[0])
		if err != nil {
			return "", err
		}
		slices.SortFunc(list, func(x, y entry) int { return cmp.Compare(y.bytes, x.bytes) })
		fmt.Fprintf(&b, "# TYPE %s counter\n", m[1])
		for _, e := range list[:min(top, len(list))] {
			fmt.Fprintf(&b, "%s{ip=%q} %d\n", m[1], e.ip, e.bytes)
		}
	}
	return b.String(), nil
}

func main() {
	top, err := strconv.Atoi(env("TOP", "100"))
	if err != nil || top < 1 {
		log.Fatal("TOP must be a positive number")
	}
	dev := os.Getenv("IFACE")
	if dev == "" {
		if dev, err = defaultIface(); err != nil {
			log.Fatal(err)
		}
	}
	if err := ensureRules(dev); err != nil {
		log.Fatal(err)
	}
	var mu sync.Mutex
	http.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		out, err := collect(dev, top)
		mu.Unlock()
		if err != nil {
			log.Print(err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		fmt.Fprint(w, out)
	})
	addr := env("LISTEN", ":9477")
	log.Printf("counting on %s, serving %s/metrics", dev, addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
