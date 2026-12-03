FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS go-toolchain

FROM --platform=$BUILDPLATFORM node:22.23.4-alpine AS web-build
COPY --from=go-toolchain /usr/local/go /usr/local/go
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local GOWORK=off NODE_OPTIONS=--max-old-space-size=4096
WORKDIR /src
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY contracts/package.json ./contracts/package.json
COPY web/package.json ./web/package.json
COPY connectors/package.json ./connectors/package.json
COPY plugin-sdk/ui/package.json ./plugin-sdk/ui/package.json
COPY cli/npm/cli ./cli/npm/cli
COPY web/scripts/apply-dependency-patches.mjs web/scripts/dependency-patches.json ./web/scripts/
COPY web/scripts/patches ./web/scripts/patches
RUN corepack enable && pnpm install --frozen-lockfile
COPY contracts ./contracts
COPY plugin-sdk/ui ./plugin-sdk/ui
COPY web ./web
RUN pnpm --filter @opensoha/contracts run check:generated && \
    pnpm --filter @opensoha/contracts run generate && \
    pnpm --filter soha-web run build && \
    rm -rf contracts/node_modules

FROM go-toolchain AS go-source
ARG TARGETOS=linux
ARG TARGETARCH
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=$GOPROXY GOWORK=/src/soha/go.work
WORKDIR /src
RUN for attempt in 1 2 3; do \
      timeout 120 apk add --no-cache git ca-certificates && exit 0; \
      echo "apk add failed on attempt ${attempt}, retrying..." >&2; \
      sleep 2; \
    done; \
    exit 1
COPY go.mod go.sum go.work go.work.sum ./soha/
COPY contracts/go.mod contracts/go.sum ./soha/contracts/
COPY cli/go.mod cli/go.sum ./soha/cli/
COPY agent/go.mod agent/go.sum ./soha/agent/
COPY . ./soha
COPY --from=web-build /src/contracts ./soha/contracts

FROM go-source AS go-build
COPY --from=web-build /src/web/dist ./soha/internal/staticassets/web/dist
ARG GOMAXPROCS=4
ENV GOMAXPROCS=$GOMAXPROCS
ARG SOHA_BUILD_VERSION=0.1.0
ARG TARGETOS=linux
ARG TARGETARCH
RUN test -f soha/internal/staticassets/web/dist/index.html
RUN if [ -z "$TARGETARCH" ]; then TARGETARCH="$(go env GOARCH)"; fi; \
    cd soha && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags embedassets -trimpath -ldflags="-s -w -X github.com/opensoha/soha/internal/application/plugin.currentSohaVersion=${SOHA_BUILD_VERSION}" -o /out/soha ./cmd/server && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/network-control ./cmd/network-control && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/ingest ./cmd/ingest && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/radius-adapter ./cmd/radius-adapter && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/radius-runtime ./cmd/radius-runtime && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/radius-runtime-executor ./cmd/radius-runtime-executor && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/outpost-runtime-executor ./cmd/outpost-runtime-executor && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/proxy-runtime-executor ./cmd/proxy-runtime-executor && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/runtime-upgrade ./cmd/runtime-upgrade && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/soha-app-gateway ./cmd/app-gateway

FROM go-source AS network-gateway-build
ARG TARGETOS=linux
ARG TARGETARCH
RUN if [ -z "$TARGETARCH" ]; then TARGETARCH="$(go env GOARCH)"; fi; \
    cd soha && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/network-gateway ./cmd/network-gateway

FROM go-source AS proxy-runtime-build
ARG TARGETOS=linux
ARG TARGETARCH
RUN if [ -z "$TARGETARCH" ]; then TARGETARCH="$(go env GOARCH)"; fi; \
    cd soha && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/soha-proxy-runtime ./cmd/proxy-runtime

FROM metacubex/mihomo:v1.19.30 AS proxy-runtime-mihomo
COPY --from=proxy-runtime-build /out/soha-proxy-runtime /usr/local/bin/soha-proxy-runtime
RUN mkdir -p /var/lib/soha-proxy-runtime && chmod 0700 /var/lib/soha-proxy-runtime
ENV SOHA_PROXY_ENGINE=mihomo SOHA_PROXY_ENGINE_BINARY=/mihomo
ENTRYPOINT ["/usr/local/bin/soha-proxy-runtime"]

FROM ghcr.io/sagernet/sing-box:v1.14.2 AS proxy-runtime-sing-box
COPY --from=proxy-runtime-build /out/soha-proxy-runtime /usr/local/bin/soha-proxy-runtime
RUN mkdir -p /var/lib/soha-proxy-runtime && chmod 0700 /var/lib/soha-proxy-runtime
ENV SOHA_PROXY_ENGINE=sing-box SOHA_PROXY_ENGINE_BINARY=/usr/local/bin/sing-box
ENTRYPOINT ["/usr/local/bin/soha-proxy-runtime"]

FROM --platform=linux/amd64 alpine:3.20 AS v2ray-archive
RUN apk add --no-cache ca-certificates curl unzip
RUN curl -fL --retry 3 --max-time 120 \
      https://github.com/v2fly/v2ray-core/releases/download/v5.53.0/v2ray-linux-64.zip \
      -o /tmp/v2ray.zip && \
    echo '6bbb8aee65a57d0b12599b4b7c842b3ad0daca4436e661d94015c447cb31b4fa  /tmp/v2ray.zip' | sha256sum -c - && \
    mkdir -p /out && unzip -q /tmp/v2ray.zip -d /out

FROM --platform=linux/amd64 alpine:3.20 AS proxy-runtime-v2ray
RUN apk add --no-cache ca-certificates
COPY --from=v2ray-archive /out/v2ray /usr/local/bin/v2ray
COPY --from=proxy-runtime-build /out/soha-proxy-runtime /usr/local/bin/soha-proxy-runtime
RUN chmod 0755 /usr/local/bin/v2ray /usr/local/bin/soha-proxy-runtime && \
    mkdir -p /var/lib/soha-proxy-runtime && chmod 0700 /var/lib/soha-proxy-runtime
ENV SOHA_PROXY_ENGINE=v2ray SOHA_PROXY_ENGINE_BINARY=/usr/local/bin/v2ray
ENTRYPOINT ["/usr/local/bin/soha-proxy-runtime"]

FROM --platform=linux/amd64 freeradius/freeradius-server:3.2.10@sha256:cc7fd136e7b03e7b332d94297530318e824a4ecfedbce54562cced723e71e812 AS radius-runtime
RUN rm -f /etc/freeradius/sites-enabled/default /etc/freeradius/sites-enabled/inner-tunnel /etc/freeradius/mods-enabled/eap
COPY deploy/freeradius/default /etc/freeradius/sites-enabled/default
COPY deploy/freeradius/eap /etc/freeradius/mods-enabled/eap
COPY deploy/freeradius/inner-tunnel /etc/freeradius/sites-enabled/soha-inner-tunnel
COPY deploy/freeradius/soha /etc/freeradius/mods-enabled/soha
COPY deploy/freeradius/soha-managed-policy /etc/freeradius/policy.d/soha-managed
COPY deploy/freeradius/clients.conf /etc/freeradius/clients.conf
COPY deploy/freeradius/entrypoint.sh /soha-radius-entrypoint.sh
COPY --from=go-build /out/radius-adapter /usr/local/bin/radius-adapter
COPY --from=go-build /out/radius-runtime /usr/local/bin/radius-runtime
RUN chmod 0755 /soha-radius-entrypoint.sh /usr/local/bin/radius-adapter /usr/local/bin/radius-runtime
EXPOSE 1812/udp 1813/udp
ENTRYPOINT ["/soha-radius-entrypoint.sh"]
CMD ["freeradius"]

FROM alpine:3.20 AS network-gateway-runtime
RUN for attempt in 1 2 3; do \
      timeout 120 apk add --no-cache ca-certificates tzdata iproute2 nftables && exit 0; \
      echo "apk add failed on attempt ${attempt}, retrying..." >&2; \
      sleep 2; \
    done; \
    exit 1
WORKDIR /app
COPY --from=network-gateway-build /out/network-gateway /app/network-gateway
RUN mkdir -p /var/lib/soha-network-gateway && chmod 0700 /var/lib/soha-network-gateway
USER 0:0
EXPOSE 51820/udp 8084
ENTRYPOINT ["/app/network-gateway"]
CMD ["run"]

FROM alpine:3.20@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc AS network-test-runtime
RUN for attempt in 1 2 3; do \
      timeout 120 apk add --no-cache ca-certificates curl iproute2 wireguard-tools && exit 0; \
      echo "apk add failed on attempt ${attempt}, retrying..." >&2; \
      sleep 2; \
    done; \
    exit 1
ENTRYPOINT ["tail", "-f", "/dev/null"]

FROM debian:bookworm-slim@sha256:88200866dfff7ea7f5cbcb6ec7c8a701889efe6fe859fe64d6990e4b07ea4171 AS radius-eap-test-runtime
RUN for attempt in 1 2 3; do \
      timeout 120 apt-get update && \
      timeout 120 apt-get install -y --no-install-recommends ca-certificates eapoltest && \
      rm -rf /var/lib/apt/lists/* && exit 0; \
      echo "apt install failed on attempt ${attempt}, retrying..." >&2; \
      sleep 2; \
    done; \
    exit 1
COPY deploy/network-test/eapol-test.sh /usr/local/bin/soha-eapol-test
RUN chmod 0755 /usr/local/bin/soha-eapol-test
ENTRYPOINT ["/usr/local/bin/soha-eapol-test"]

FROM alpine:3.20 AS app-gateway-runtime
RUN addgroup -S -g 10001 soha && adduser -S -D -H -u 10001 -G soha soha && apk add --no-cache ca-certificates tzdata
COPY --from=go-build /out/soha-app-gateway /usr/local/bin/soha-app-gateway
RUN chmod 0755 /usr/local/bin/soha-app-gateway
USER 10001:10001
EXPOSE 8090 8091
ENTRYPOINT ["/usr/local/bin/soha-app-gateway"]

FROM alpine:3.20 AS soha-runtime
RUN addgroup -S -g 10001 soha && adduser -S -D -H -u 10001 -G soha soha && apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-build /out/soha /app/soha
COPY --from=go-build /out/network-control /app/network-control
COPY --from=go-build /out/ingest /app/ingest
COPY --from=go-build /out/outpost-runtime-executor /app/outpost-runtime-executor
COPY --from=go-build /out/proxy-runtime-executor /app/proxy-runtime-executor
COPY --from=go-build /out/radius-runtime-executor /app/radius-runtime-executor
COPY --from=go-build /out/runtime-upgrade /app/runtime-upgrade
COPY --from=go-build /out/soha-app-gateway /usr/local/bin/soha-app-gateway
COPY configs/config.example.yaml /app/configs/config.yaml
COPY migrations /app/migrations
COPY deploy/entrypoint.sh /app/entrypoint.sh
ENV SOHA_CONFIG_FILE=/app/configs/config.yaml \
    SOHA_PLUGINS_COMPANION_STORAGE_DIR=/app/data/companion
RUN mkdir -p /app/data && chown 10001:10001 /app/data && chmod 0755 /app/entrypoint.sh /usr/local/bin/soha-app-gateway
USER 10001:10001
EXPOSE 8080 8082 8083
ENTRYPOINT ["/app/entrypoint.sh"]
CMD ["/app/soha"]
