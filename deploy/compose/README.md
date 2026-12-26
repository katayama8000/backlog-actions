# Self-hosted Compose pilot

For a trusted repository, use [server.yaml](server.yaml) on the management host and [worker.yaml](worker.yaml) on a dedicated Linux VM. Install Docker Engine and Compose v2 with `up --wait` support on each host. Use the same release bundle or source revision on both hosts. Run Make from the top directory and raw Compose commands from `deploy/compose`.

**Release bundles** contain a `RELEASE_IMAGE` file and pull a pinned GHCR image. In the raw Compose examples below, use `pull server` or `pull worker` in place of `build server` or `build worker`. Make selects the correct operation automatically. Source checkouts build locally.

| Host | Services and access |
| --- | --- |
| Management | Receiver and read-only dashboard, shared SQLite volume, webhook and worker tokens. Neither container mounts the Docker socket or SSH credentials. |
| Dedicated VM | One outbound worker. Only this container mounts the Docker socket, a read-only checkout directory and the worker token. No published ports or shared database. |

**Use only trusted code.** The worker controls its Docker host. Keep production credentials off the VM and restrict its network access. Process separation does not sandbox individual jobs. This example handles pushes to one branch. PR API integration and dashboard retries are outside this configuration.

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

## Optional package downloads

Use this on a dedicated Linux worker with Docker Engine 28+ supporting isolated bridge gateways, BuildKit and Compose v2. Use a dedicated Docker daemon for a single trust domain. Leave `JOB_NETWORK=none` for offline jobs. To enable live installs for every job on this worker, run once on the same Docker daemon used by act, from the bundle or repository root:

```sh
make packages-up
```

Set `JOB_NETWORK=packages` in `deploy/compose/worker.env` and run `make worker-up`. Native users set the same variable on the process running act. The tools image stays local. Rebuild it after upgrades or image cleanup. Dependency changes only require a push. No lockfile upload, per-project cache or registry token is needed.

The jobs network is an internal bridge with an isolated gateway. Only the proxy also joins an outbound network. Never attach other services or replace the named network. In packages mode, the proxy accepts CONNECT on port 443 for registry.npmjs.org, registry.yarnpkg.com, pypi.org, files.pythonhosted.org, proxy.golang.org and sum.golang.org. It checks IPv4 addresses before connecting. There is no direct fallback for Go modules. Redirects to unlisted hosts, private registries, Git dependencies and downloads from other sites can fail.

**Use trusted code only.** This is a destination filter, not a read-only mirror. TLS tunnels to allowed addresses can carry uploads. Package scripts have the same access as other job code. Concurrent jobs on this bridge may reach each other. Keep worker credentials and unrelated workloads off this network. Enforce host and cloud firewall rules independently and verify isolation on the target host.

To disable, restore `JOB_NETWORK=none`, restart the worker, drain active jobs and run `make packages-down`. The package stack is separate from `make worker-down`.

## Optional public internet access

For trusted projects that need external APIs, choose `internet` instead of `packages`. This mode **allows data to leave the worker**. Both modes require the Docker setup described above and use separate internal networks. Keep `none` as the default for projects that need neither.

1. Set `JOB_NETWORK=internet` in `deploy/compose/worker.env`. Add any publicly routed host, company and management IP ranges to `JOB_DENY_CIDRS` as comma-separated IPv4 CIDRs. Use `/32` for a single IP. For native deployments export the variables in the shell running Make and set the mode on the executor.
2. Run `make internet-up` and then `make worker-up` from the repository or bundle root. Re-run `make internet-up` after changing the deny list. Confirm the proxy starts successfully. Drain jobs before changing modes.
3. Run `curl -fsSL https://example.com/` in a workflow step. Clients must use the image's HTTP proxy variables. Some tools require extra proxy configuration.
4. To disable, restore `JOB_NETWORK=none`, restart the worker and run `make internet-down`.

The proxy forwards HTTP on port 80 and CONNECT tunnels on 443. It resolves IPv4 addresses, rejects the entire result if any address is private, loopback, link-local, reserved or explicitly denied, then dials a checked address. There is no direct internet route. IPv6, SSH and arbitrary outbound ports are unsupported. Public addresses used by your infrastructure are **not** identified automatically. A proxy cannot prevent uploads, isolate peers on the same bridge or protect services exposed through public endpoints. Enforce your network policy on the host too. This mode does not restrict access to a list of approved APIs.
