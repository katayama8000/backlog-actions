# Self-hosted Compose pilot

For a trusted repository, use [server.yaml](server.yaml) on the management host and [worker.yaml](worker.yaml) on a dedicated Linux VM. Install Docker Engine and Compose v2 with `up --wait` support on each host. Use the same release bundle or source revision on both hosts. Run Make from the top directory and raw Compose commands from `deploy/compose`.

**Release bundles** contain a `RELEASE_IMAGE` file and pull a pinned GHCR image. In the raw Compose examples below, use `pull server` or `pull worker` in place of `build server` or `build worker`. Make selects the correct operation automatically. Source checkouts build locally.

| Host | Services and access |
| --- | --- |
| Management | Receiver and read-only dashboard, shared SQLite volume, webhook and worker tokens. Neither container mounts the Docker socket or SSH credentials. |
| Dedicated VM | One outbound worker. Only this container mounts the Docker socket, a read-only checkout directory and the worker token. No published ports or shared database. |

**Use only trusted code.** The worker controls its Docker host. Keep production credentials off the VM and restrict its network access. Process separation does not sandbox individual jobs. This example handles pushes to one branch. PR API integration and dashboard retries are outside this configuration.

> [!WARNING]
> Leave `JOB_NETWORK=none` unless you have [verified network restrictions](README.md#job-networking) on the worker. With `bridge`, any job or install script may reach internal services and cloud metadata or upload data. The application does not filter traffic. A shell variable can override the setting in `worker.env`.

## Make shortcuts

Run `make help` from the **top directory**. The following GNU Make targets wrap the Compose commands below. Use only the column for the current host.

| Action | Management host | Dedicated worker VM |
| --- | --- | --- |
| Copy example without overwriting settings | `make server-init` | `make worker-init` |
| Validate configuration | `make server-check` | `make worker-check` |
| Validate, pull or build and wait for healthy services | `make server-up` | `make worker-up` |
| Show status | `make server-ps` | `make worker-ps` |
| Follow logs | `make server-logs` | `make worker-logs` |
| Stop and keep volumes | `make server-down` | `make worker-down` |

After initialization, edit the corresponding file in `deploy/compose/` and complete the secret, proxy and SSH setup below before starting services. The check targets validate Compose settings only.

## 1. Management host

Copy the example and set the exact Backlog Git SSH URL and trusted branch. Use absolute paths for secret files outside the checkout. The examples assume a rootful Linux Docker engine with UID 10001 mapped directly to the host. Ensure that UID is dedicated to this service. Adjust ownership for user namespaces.

```sh
cp server.env.example server.env
```

On a fresh installation, as an administrator, create **two different** 64-character lowercase hex tokens. The following commands refuse to overwrite existing files.

```sh
(
  set -euC
  umask 077
  install -d -m 0700 /etc/backlog-actions
  for name in webhook_token worker_token; do
    openssl rand -hex 32 > "/etc/backlog-actions/$name"
    chown 10001 "/etc/backlog-actions/$name"
    chmod 0400 "/etc/backlog-actions/$name"
  done
)
```

Compose mounts these files as secrets. Keep token values out of the env files and version control. Run Compose with permission to access the source paths. Start the receiver before registering a webhook.

```sh
docker compose --env-file server.env -f server.yaml config -q
docker compose --env-file server.env -f server.yaml build server
docker compose --env-file server.env -f server.yaml up -d --no-build --pull never --wait
docker compose --env-file server.env -f server.yaml ps
```

Confirm the receiver logs `Remote worker mode enabled`. Open the dashboard on the management host at `http://127.0.0.1:8081/` or use an SSH tunnel. It has no built-in authentication. Keep both port bindings on loopback.

Configure a host reverse proxy with a trusted TLS certificate as described in the [worker guide](../../docs/WORKER.md#prepare-the-receiver). Forward only `POST /webhook/<webhook-token>` from Backlog to `127.0.0.1:8080`. Use a private HTTPS origin for `POST /worker/*` to the same listener. Allow the worker VM to reach it and forward the Authorization header. Disable credential and URL logging. Allow 2 MiB request bodies and at least 40 seconds for replies. The proxy is not included.

## 2. Dedicated worker VM

- Transfer only `worker_token` from the server using a secure channel. Install it as a file readable by UID 10001, mode 0400.
- Create a dedicated SSH directory containing `id_ed25519` and verified `known_hosts`. Give UID 10001 ownership, mode 0700 on the directory and 0600 on the key. Grant the identity read-only access to the selected repository. Verify the host key independently.
- Copy `worker.env.example` to `worker.env`. Set `SERVER_URL` to the private HTTPS origin without a path. Set `DOCKER_GID` to the numeric output of `stat -c %g /var/run/docker.sock`. Check both absolute file paths.

```sh
docker compose --env-file worker.env -f worker.yaml config -q
docker compose --env-file worker.env -f worker.yaml build worker
docker compose --env-file worker.env -f worker.yaml up -d --no-build --pull never --wait
docker compose --env-file worker.env -f worker.yaml ps
```

The worker probe checks for readable, nonempty SSH files, pings the Docker socket and verifies API credentials over HTTPS. It never claims a job. Check SSH access separately using the configured URL and branch:

```sh
docker compose --env-file worker.env -f worker.yaml exec -T worker \
  git ls-remote --exit-code demo@demo.git.backlog.com:/DEMO/app.git refs/heads/main
```

## 3. Verify and operate

Register the HTTPS webhook in the Backlog project for Git pushes. Push a test workflow under `.backlog/workflows/` to the configured branch. Confirm the SHA, output and final status in the dashboard.

- For a failed probe, inspect `docker compose --env-file worker.env -f worker.yaml logs --tail=50 worker` and run `docker compose --env-file worker.env -f worker.yaml exec -T worker backlog-actions healthcheck worker https://ci-worker-api.example.com` with the actual private origin. Check permissions, certificate trust and that both tokens match.
- Each service restarts after process exit unless manually stopped. An unhealthy probe alone does not restart a container.
- Before upgrades or token rotation, pause deliveries and drain pending and active work. Stop both stacks using their respective Compose arguments with `down`. Keep the history volume. Back up the stopped server volume, replace secrets on the appropriate hosts, then repeat the start steps. Never use `down -v` on the management host unless intentionally deleting history.
- See [worker failure behavior](../../docs/WORKER.md#failure-behavior) for expiry and recovery. The database retains remote mode across restarts.

## Job networking

The worker accepts two values for `JOB_NETWORK`. The default, `none`, uses the stock Node image with loopback only. `bridge` uses Docker's default bridge and a local tools image with Node, npm, Python, pip, Go, Git and curl. Workflow files cannot select a network. The setting affects all jobs on that worker.

**Before enabling bridge**, use a dedicated Docker host for trusted projects. The application does not filter destinations. A job may reach the host via its gateway, other containers, internal services and cloud metadata. It can also send data to external services.

1. Configure the host and upstream firewalls for container traffic. Restrict access to the host itself, peer containers, internal networks, management services and metadata endpoints. Disable instance metadata where possible. Check both IPv4 and IPv6. Review [Docker firewall behavior](https://docs.docker.com/engine/network/packet-filtering-firewalls/) for your backend.
2. Verify the rules from a disposable bridge container on that host. Use controlled test services for permitted and denied destinations. Confirm required registry access and verify the denied requests in firewall logs. Keep jobs offline if you cannot enforce these restrictions.
3. From the repository or bundle root run `make runner-build` on the Docker daemon used by act. Repeat after upgrades or image cleanup. No rebuild is required when project dependencies change.
4. Set `JOB_NETWORK=bridge` in `deploy/compose/worker.env` and run `make worker-up`. For native execution set the variable on the process running act, including local retry handlers.
5. To revert, drain running jobs, set `JOB_NETWORK=none` and restart the worker. Running containers retain their original network.

Both modes keep the job CPU and memory limits and disable the default Docker socket mount. The worker itself still needs Docker, checkout and API access.

## Optional GitHub Actions

**External actions can read the checkout, change later steps and send data over the worker network.** Only approve code you trust for every project on this worker. Never put secrets in inputs or workflow files. The operator must review the action, bundled dependencies and any runtime downloads. Pinning the action does not pin downloaded tools.

1. Follow the [bridge setup](#job-networking). Rebuild the tools image with `make runner-build` when upgrading. The bridge image now uses Ubuntu 24.04 with Node, Python and Go.
2. Edit `deploy/compose/worker.env`. Choose one policy below. Use `JOB_ACTIONS=none` (default) to keep external actions disabled.
3. Run `make worker-up`. For native execution set the variables on the executor. Offline mode always rejects external actions. To revoke approval, drain active jobs, restore `none` and restart the worker.

| Example policy | Effect |
| --- | --- |
| `JOB_ACTIONS=actions/setup-node@49933ea5288caeca8642d1e84afbd3f7d6820020` | Only that commit. Use the same full SHA in the workflow. |
| `JOB_ACTIONS=actions/*` | Allow published tags and currently tagged commits of supported actions from `actions`. |
| `JOB_ACTIONS=actions/*,example-org/*` | Trust both accounts. Replace the example with an owner you have reviewed. |
| `JOB_ACTIONS=*` | Trust every public owner. Avoid on shared workers. |

Use `*` or `none` alone. An empty setting also disables external actions. Lists can combine exact pins and owner rules. Any matching rule grants access, so adding a pin alongside a wildcard for the same owner does not narrow the wildcard. Use the same spelling and case in the workflow and policy. The earlier preview value `setup` has been removed. Replace it with reviewed pins or explicitly choose `actions/*` for broader access.

With an owner rule such as `actions/*`, the worker checks that a requested SHA is the exact commit of a current tag in the named repository. Both lightweight and annotated tags count. Older commits in the history do not qualify on ancestry alone. Missing tags or a failed tag lookup stop execution. The worker fetches the requested SHA and verifies it before checkout.

An explicit `owner/repo@SHA` approval takes precedence and can allow a reviewed untagged commit. The global `*` also permits untagged commits. Neither mode checks the tag list. A tag is evidence that the repository currently references a commit, not a signature or a security review.

Wildcard rules accept simple tag names or full lowercase commit SHAs. Tags can move, including before a retry. A missing tag never falls back to a branch. Branches, subdirectories and nested or Docker actions are unsupported. The `actions/checkout` name is reserved for the local Backlog checkout.

The worker fetches each referenced commit from GitHub over HTTPS into temporary storage for the workflow, checks the JavaScript metadata and passes the local copy to act. This fetch runs on the worker outside the job network. The job itself downloads tools through the bridge. Account for both paths in firewall rules. Workflow logs record the selected commit. No private GitHub credentials are required.

## Cleanup and log retention

The server keeps logs indefinitely by default. To keep 30 days of output, back up
SQLite first, set `LOG_RETENTION_DAYS=30` in `server.env`, then run `make server-up`.
Use a whole number from 1 to 36500, or 0 to disable expiration.

At startup and hourly, the server replaces older completed runs' log text with
`[Log expired by retention policy]`. This applies to existing logs immediately.
Run history, results and retry information remain. Disabling expiration cannot
restore removed text. SQLite can reuse space without shrinking the database file.
Manage backup retention and disk alerts separately.

Checkouts, event files and downloaded Actions are removed after execution.
Use a local temporary filesystem with file locking. When allocating a workspace,
the process also checks its private temporary directory for abandoned workspaces.
Only marked, unlocked workspaces older than one hour qualify. Older releases'
unmarked files are left alone.

On cancellation the worker gives act up to ten seconds to clean up. A hard
shutdown can still leave Docker resources behind. Operators should monitor
disk usage and review leftover containers, volumes and cached images on the
worker host. The application never runs a system-wide Docker prune.
