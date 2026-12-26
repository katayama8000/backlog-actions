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

## Optional offline npm cache

An operator can prepare a local job image from a reviewed npm v2 or v3 lockfile. The worker uses one cache for **all jobs on that worker**. Only use public dependencies that every job may read. Leave `JOB_NPM_CACHE_ID` empty to use the stock Node image.

On the worker's Docker host, run the trusted helper from the release bundle or this repository. Use the same Docker daemon as the worker and a BuildKit builder that loads images locally. Do not run a helper supplied by the project being tested.

```sh
sh deploy/compose/npm/prepare.sh /path/to/reviewed/package-lock.json
```

Copy the printed `JOB_NPM_CACHE_ID=...` line (the lockfile SHA-256) into `deploy/compose/worker.env`, replacing the existing setting. Run `make worker-up`. For native execution, set the same variable on the process running act. Repeat on each worker after reviewing a lockfile change. Keep the image on the daemon. Clear the setting and restart the worker to revert.

The preparation step needs registry access. It builds from the stock Node image, downloads only HTTPS tarballs from registry.npmjs.org without redirects, verifies their SHA-512 integrity and seeds npm without running install scripts. It does not copy the checkout, npm credentials or the lockfile into the final image. Protect the builder and review the lockfile before use. Integrity checks do not establish that a package is trustworthy.

Use plain `actions/checkout@v4`, then run `npm ci`, `npm test` and `npm run build` in separate steps. `npm install` also works with a matching lockfile. Job containers remain offline, including during package install scripts. Uncached dependencies fail. Private registries, Git or file dependencies, workspace links and packages that download extra binaries at install time are outside this setup.
