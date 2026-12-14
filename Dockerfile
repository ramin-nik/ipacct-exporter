FROM docker.arvancloud.ir/golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ipacct-exporter .

FROM docker.arvancloud.ir/alpine:3.22
RUN sed -i 's|dl-cdn.alpinelinux.org|mirror.arvancloud.ir|g' /etc/apk/repositories \
 && apk add --no-cache nftables
COPY --from=build /ipacct-exporter /usr/local/bin/
ENTRYPOINT ["ipacct-exporter"]