FROM golang:1.27.5-trixie AS go
COPY proxy.go /src/proxy.go
RUN CGO_ENABLED=0 go build -trimpath -o /proxy /src/proxy.go

FROM scratch AS proxy
COPY --from=go /proxy /proxy
USER 65534:65534
ENTRYPOINT ["/proxy"]

FROM node:26.15.1-trixie-slim AS runner
COPY --from=go /usr/local/go /usr/local/go
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl git python3-venv \
    && python3 -m venv /opt/python && rm -rf /var/lib/apt/lists/*
ENV PATH="/opt/python/bin:/usr/local/go/bin:${PATH}" \
    HTTPS_PROXY=http://registry:3128 https_proxy=http://registry:3128 \
    HTTP_PROXY=http://registry:3128 http_proxy=http://registry:3128 \
    NO_PROXY=localhost,127.0.0.1 no_proxy=localhost,127.0.0.1 \
    GOPROXY=https://proxy.golang.org GOTOOLCHAIN=local
