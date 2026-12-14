# ipacct-exporter

A small Prometheus exporter that shows **how much each remote IP downloaded from and uploaded to a Linux server**.

The Linux kernel does the counting with nftables, so there is no packet capture and no external database. The exporter is a single Go program with no third-party modules.

## Metrics

| Metric | Meaning |
|---|---|
| `ip_receive_bytes_total{ip}` | Bytes the server received from this IP |
| `ip_transmit_bytes_total{ip}` | Bytes the server sent to this IP |

## Requirements

- Linux with nftables support in the kernel
- Docker with the Compose plugin
- Ansible (only for deploying to many servers)

## Quick start

```bash
docker compose up -d --build
curl http://127.0.0.1:9477/metrics
```

### Building behind a mirror

```bash
docker build --network host \
  --build-arg ALPINE_MIRROR=mirror.arvancloud.ir \
  -t ipacct-exporter:1.0 .
docker compose up -d --no-build
```

`--network host` helps when DNS does not work inside the build container.

## Configuration

Set these under `environment` in `docker-compose.yml`.

| Variable | Default | Meaning |
|---|---|---|
| `LISTEN` | `:9477` | Address and port to serve on |
| `TOP` | `100` | Number of IPs exported per direction |
| `IFACE` | default-route interface | Network interface to count |

If you change the port, also change it in the health check in `deploy.yml`.

## Deploy to many servers

```bash
docker compose build
docker save ipacct-exporter:1.0 -o ipacct-exporter.tar
cp inventory.example.ini inventory.ini   # then edit it
ansible-playbook -i inventory.ini deploy.yml
```

The servers need no internet access, because the playbook copies the image to them.

## Prometheus

```yaml
scrape_configs:
  - job_name: ipacct
    scrape_interval: 15s
    static_configs:
      - targets: ["10.0.0.11:9477", "10.0.0.12:9477"]
```

## Grafana queries

```promql
# Download speed, top 10 IPs (bits/sec)
topk(10, rate(ip_receive_bytes_total{job="ipacct"}[5m]) * 8)

# Upload speed, top 10 IPs (bits/sec)
topk(10, rate(ip_transmit_bytes_total{job="ipacct"}[5m]) * 8)

# Total downloaded in the selected time range (bytes, instant query)
topk(20, increase(ip_receive_bytes_total{job="ipacct"}[$__range]))
```

## How it works

The exporter creates its own nftables table, `inet ipacct`, with two sets that count bytes per IP. The rules only count: they never drop or change traffic.

## Limitations

- IPv4 only.
- One network interface.
- No port, protocol or application breakdown.
- An IP's counter is removed after 1 hour without traffic.
- Only the top `TOP` IPs by total bytes are exported.

## Security

The exporter has **no authentication or TLS**. Allow its port only from your Prometheus server. The container uses the host network and the `NET_ADMIN` capability.

## Uninstall

```bash
docker compose down
sudo nft delete table inet ipacct
```
