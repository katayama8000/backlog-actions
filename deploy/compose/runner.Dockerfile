FROM golang:1.27.5-trixie AS go

FROM node:26.15.1-trixie-slim AS runner
COPY --from=go /usr/local/go /usr/local/go
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl git python3-venv \
    && python3 -m venv /opt/python && rm -rf /var/lib/apt/lists/*
ENV PATH="/opt/python/bin:/usr/local/go/bin:${PATH}"
