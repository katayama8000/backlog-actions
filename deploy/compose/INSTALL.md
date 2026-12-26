# Backlog Actions Compose release

**Unofficial technology preview.** This independent project is not provided or supported by Nulab. Use only trusted test repositories on isolated infrastructure. Do not deploy to production.

> [!WARNING]
> Leave `JOB_NETWORK=none` unless you have [verified network restrictions](README.md#job-networking) on the worker. With `bridge`, any job or install script may reach internal services and cloud metadata or upload data. The application does not filter traffic. A shell variable can override the setting in `worker.env`.

This bundle runs one trusted Backlog project's push builds on a management server and a dedicated Linux worker VM. Docker Engine, Docker Compose v2 with `--wait` support and GNU Make are sufficient to start the stacks. No source checkout or Go installation is required.

1. Download `backlog-actions-compose.tar.gz` and `SHA256SUMS` from the same GitHub release. On each Linux host, verify and unpack the bundle in a new directory.

   ```sh
   grep '  backlog-actions-compose.tar.gz$' SHA256SUMS | sha256sum --check -
   tar -xzf backlog-actions-compose.tar.gz
   cd backlog-actions-compose
   cat RELEASE_IMAGE
   ```

2. Both hosts must be able to pull the image in `RELEASE_IMAGE`. For a private package, obtain read access and use `docker login ghcr.io` on both hosts. Keep registry credentials separate from webhook and worker tokens.
3. Follow the [installation guide](README.md) for tokens, SSH, the HTTPS reverse proxy and the Backlog webhook. Use `make server-init` on the management host and `make worker-init` on the VM. Edit the corresponding env file before starting either service.
4. Run `make server-up` on the management host, then `make worker-up` on the VM. Both use the same image index pinned by digest. Docker selects linux/amd64 or linux/arm64. Use `make help` for logs, status and shutdown.

For upgrades, drain the queue and back up history before switching bundles. Copy the previous env files into the new bundle after checking changes in the examples. Retain the old bundle and matching database backup for rollback. Do not delete the history volume.
