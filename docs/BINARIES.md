# Native binaries

The [build workflow](../.github/workflows/binaries.yml) builds with CGO on each target, runs the Go tests and starts the dashboard with an empty tool path. Use **Actions → Release builds → Run workflow** for a trial build. Download the artifact for your machine and unzip it. Manual runs build and test both Linux images without pushing to GHCR or preparing a release. Neither operation updates a server.

## Container publication and release drafts

Pushing a Docker-compatible version tag matching `v*` (for example `v0.1.0`) triggers publication. After the four native builds pass, the workflow builds and smoke-tests the Docker image on native Linux amd64 and arm64 runners. A separate job uses the repository token with package write access to push both tested images under unique build tags and create `ghcr.io/<owner>/<repo>:<version>`. It verifies the index platforms. There is no floating `latest` tag.

**The image is pushed before the GitHub release is published.** Review repository package permissions before tagging. GHCR [defaults new packages to private](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry). Confirm the intended customers have pull access. The workflow does not change visibility.

The release remains a draft with four native binaries, `backlog-actions-compose.tar.gz` and `SHA256SUMS`. The [Compose bundle](../deploy/compose/INSTALL.md) pins the index digest so both hosts use the tested release even if the tag moves. Verify package access and review the draft before publishing.

| Machine | Artifact |
| --- | --- |
| Linux x86-64 | backlog-actions-linux-amd64 |
| Linux ARM64 | backlog-actions-linux-arm64 |
| Mac with Apple silicon | backlog-actions-darwin-arm64 |
| Intel Mac | backlog-actions-darwin-amd64 |

The Linux builds target Ubuntu 24.04 with glibc. Other distributions may need a local rebuild. The Mac binaries are unsigned by a Developer ID. Only run builds you trust.

## Try the dashboard

For a release, compare the file's SHA-256 digest with the corresponding entry in SHA256SUMS. Replace the filename below with your download.

```sh
chmod +x backlog-actions-linux-amd64
./backlog-actions-linux-amd64 dashboard
```

Open http://127.0.0.1:8081/. The binary includes the web assets and SQLite driver. The dashboard creates `runs.db` in the working directory. Starting without arguments listens for demo notifications on localhost port 8080. Neither operation requires Go or Docker. Running a workflow or retrying one requires Git, act and a running Docker engine.

## Deploy on a dedicated Linux host

1. Install the verified binary as `/usr/local/bin/backlog-actions`. Use a dedicated account and create a private writable data directory for it. Keep the application file separate from the database.
2. Install Git, SSH, act and Docker. Configure read-only SSH checkout and verify host keys. Use only trusted branches and repositories. Review [production risks](PRODUCTION.md) before connecting a project.
3. Use two supervised processes, for example two systemd services. Set `RUNS_DB=/var/lib/backlog-actions/runs.db` for both and leave LISTEN_HOST unset. Give only the receiver the webhook token and, for project discovery or PRs, the API key. Use protected configuration files outside the checkout.
   - Receiver: `/usr/local/bin/backlog-actions serve-project demo.backlog.com DEMO main`
   - Dashboard: `/usr/local/bin/backlog-actions dashboard`
4. Follow the [project webhook instructions](../README.md#trigger-a-trusted-build-from-a-project-webhook). Forward only the webhook endpoint through HTTPS to localhost port 8080. Keep the dashboard private, for example via an SSH tunnel. The native dashboard can start retries, so protect its access like the runner's.
5. Verify a trusted test push and inspect its logs. Before upgrading, pause incoming deliveries, drain the queue, stop both processes and back up the database. Replace the binary, restart both processes and verify history. Retain the previous binary and matching database backup for rollback.
