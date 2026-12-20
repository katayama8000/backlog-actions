# syntax=docker/dockerfile:1
FROM golang:1.27.5-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal/ ./internal/
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath -o /out/backlog-actions .

FROM golang:1.27.5-trixie AS act
ARG TARGETARCH
RUN set -eu; \
    case "$TARGETARCH" in \
      arm64) arch=arm64; digest=e7544abd0d74a06fd63a158a45c0f935c54a3f8759bf4c615034b1eb66d3a950 ;; \
      amd64) arch=x86_64; digest=244abf6b011257ae959be907d618a8243863991020190c9107e151b545e32cdd ;; \
      *) exit 1 ;; \
    esac; \
    curl -fsSL --retry 3 "https://github.com/nektos/act/releases/download/v0.2.99/act_Linux_${arch}.tar.gz" -o /tmp/act.tar.gz; \
    echo "$digest  /tmp/act.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/act.tar.gz -C /usr/local/bin act

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git openssh-client \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --uid 10001 --create-home runner \
    && install -d -o runner -g runner /data
COPY --from=act /usr/local/bin/act /usr/local/bin/
COPY --from=build /out/backlog-actions /usr/local/bin/
ENV LISTEN_HOST=0.0.0.0 RUNS_DB=/data/runs.db
WORKDIR /home/runner
USER runner
EXPOSE 8080 8081
ENTRYPOINT ["backlog-actions"]
