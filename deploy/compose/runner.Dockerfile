FROM golang:1.27.5-trixie AS go
FROM node:26.15.1-trixie-slim AS node
FROM ubuntu:24.04
COPY --from=go /usr/local/go /usr/local/go
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates curl git python3-venv xz-utils unzip libstdc++6 libatomic1 lsb-release \
    && ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
    && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
    && python3 -m venv /opt/python && rm -rf /var/lib/apt/lists/*
ENV PATH="/opt/python/bin:/usr/local/go/bin:${PATH}"
