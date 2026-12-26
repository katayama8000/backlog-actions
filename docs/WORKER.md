# Run a separate worker

For containers, follow the [two-host Compose guide](../deploy/compose/README.md). The commands below use native binaries.

Use this experimental mode with one trusted project and a dedicated worker VM. Each receiver supports one active assignment. The receiver and native dashboard share SQLite. Only the worker needs Git, SSH checkout access, act and Docker. The worker opens outbound connections and listens on no port.

```mermaid
flowchart LR
    Backlog -->|project webhook| Receiver
    Dashboard -->|retry| SQLite
    Receiver <--> SQLite
    Worker -->|claim, start, logs, result| Receiver
    Worker -->|SSH| Git
    Worker --> act --> Docker
```

## Prepare the receiver

1. Install the same binary version on both hosts. Stop the old receiver and dashboard, drain work and back up the database before switching. Use a separate database for each receiver.
2. Generate two independent secrets with separate invocations of `openssl rand -hex 32`. Store them in secret files readable only by the service account. Copy only the worker secret to the worker through a secure channel. Keep the webhook secret and any Backlog API key on the receiver.
3. Terminate HTTPS at a trusted reverse proxy on the receiver. Publish only the project webhook path to Backlog. Route `/worker/` through a private HTTPS origin to the same listener. Forward the Authorization header, allow 2 MiB bodies, allow at least 40 seconds for a response and disable logging of credentials, request bodies and webhook URLs. Keep the dashboard private.

Example receiver environment for a fixed repository, with existing writable data directory and secret files:

```sh
export RUNS_DB=/var/lib/backlog-actions/runs.db
export WEBHOOK_TOKEN="$(cat /run/secrets/backlog-webhook)"
export WORKER_TOKEN="$(cat /run/secrets/backlog-worker)"
backlog-actions serve demo@demo.git.backlog.com:/DEMO/app.git main
```

Confirm the receiver prints `Remote worker mode enabled` before sending a push. Configure the project webhook for Git pushes to `/webhook/<webhook-token>` over HTTPS. The same setting works with `serve-project`. Start the native dashboard in a separate shell with the same database path:

```sh
RUNS_DB=/var/lib/backlog-actions/runs.db backlog-actions dashboard
```

**Switching modes** — A fresh database without WORKER_TOKEN uses the existing in-process worker. Enabling remote mode writes a persistent marker. Subsequent receiver starts require a valid worker token. The dashboard consults the marker when reserving retries. Do not use an older binary against this database. To go back, stop the processes and use a separate database or the matching pre-switch backup. Rotate the worker secret on both hosts after draining work.

## Start the worker

Configure a scoped read-only checkout identity, verified SSH host keys, Git, act and a dedicated Docker engine. Do not mount the server database on the worker. The URL must be a trusted HTTPS origin without a path. For a same-machine smoke test only, use `http://127.0.0.1:8080` with a disposable environment.

```sh
export WORKER_TOKEN="$(cat /run/secrets/backlog-worker)"
backlog-actions worker https://ci-worker-api.example.com
```

Push a test commit, check the dashboard and retry a failed run. With the worker offline, new pushes stay queued. A queued retry has its own run ID. It uses the original SHA and saved PR event, subject to the current repository and branch allowlist. CLI manual runs and the local webhook demo still execute locally.

## Failure behavior

- The worker polls every two seconds when idle. A claim atomically creates or reserves a run and takes a six-minute lease. The worker verifies the Git tip. The server checks the reported revision and validates PRs using its own API key before allowing execution. A stale push is skipped. No retry button appears until a SHA is recorded.
- Pushes can add PR synchronization jobs to the FIFO queue at start. These internal jobs can take the queue beyond the eight-job admission threshold. New webhooks and retries receive 503 while the queue is full.
- The worker has a five-minute deadline. It uploads changed log snapshots about every three seconds and sends the first MiB plus any truncation marker with its result. A failed final upload can leave the outcome unknown. Inspect external side effects before retrying.
- The receiver checks for expired leases every five seconds. A lost worker leaves a failed attempt, with no automatic replay. Restarting the receiver preserves the lease. Late reports cannot overwrite another attempt. The receiver [deduplicates deliveries](BACKLOG.md#repeated-deliveries) for 24 hours.
- A worker token grants access to jobs and permission to report results. Treat the worker as trusted. Process separation alone does not sandbox workflows. See [production risks](PRODUCTION.md).
