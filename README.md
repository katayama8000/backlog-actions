<img src="internal/dashboard/favicon.svg" alt="" width="80" height="80">

# backlog-actions

**個人開発の非公式プロジェクトです。株式会社ヌーラボが提供・サポートする Backlog の公式機能ではありません。**

Backlog Git への push をきっかけに、自分の環境でテストを実行し、結果とログをブラウザで確認できる CI ツールです。現在は技術プレビューです。信頼できるリポジトリを隔離した検証環境でのみお試しください。本番環境での利用は推奨していません。

**Unofficial technology preview.** This independent project is not provided or supported by Nulab. It runs workflows from `.backlog/workflows/` on Backlog Git pushes using [act](https://github.com/nektos/act) and Docker. A local dashboard shows the commit, status and logs for each run. Workflow compatibility is limited to the supported subset.

> [!WARNING]
> Use a dedicated test machine and trusted code only. Workflows and dependencies can execute arbitrary commands. The worker controls its Docker host. Keep production credentials off the machine. The demo webhook and dashboard have no built-in authentication. Keep them private. Read the [production risks](docs/PRODUCTION.md) before testing.

[Watch the dashboard demo](docs/images/demo.gif) · [MIT license](LICENSE)

![A successful Backlog Git push with the test step expanded in the dashboard](docs/images/dashboard.png)

*Demo from a real webhook run. Space, project, branch and commit identifiers have been replaced.*

[Separate worker](docs/WORKER.md) · [Native binaries and deployment](docs/BINARIES.md) · [Architecture and push flow](docs/ARCHITECTURE.md) · [Database schema](docs/DATABASE.md) · [Roadmap](docs/ROADMAP.md) · [Production risks](docs/PRODUCTION.md)

## Where to start

- [Try the local demo](#run-with-docker-compose) to receive a sample push without executing code.
- [Run a local workflow](#run-a-local-workflow) to try Git checkout and Docker execution.
- [Set up a separate worker](deploy/compose/README.md) to test a trusted branch on a dedicated VM.

## Project layout

- `main.go` selects the command and listening address.
- `internal/ci/` handles webhooks, the queue, commit verification and run recording.
- `internal/executor/` checks out verified commits, filters workflow files and runs act.
- `internal/history/` stores run status and logs in SQLite.
- `internal/dashboard/` serves the run list and log detail page.
- `docs/` contains the architecture diagrams and development roadmap.

Tests live next to the code they cover. Run the suite with `go test ./...`.

## Install from a release

Download `backlog-actions-compose.tar.gz` and `SHA256SUMS` from a release that includes the Compose bundle. Follow the [installation guide](deploy/compose/INSTALL.md) to run the versioned GHCR image without cloning the repository. See [release builds](docs/BINARIES.md) for publication and access requirements.

## Run with Docker Compose

For automatic push builds on separate hosts, follow the [self-hosted Compose guide](deploy/compose/README.md). Run `make help` at the repository root for development commands and [Compose shortcuts](deploy/compose/README.md#make-shortcuts). The root Compose file below starts the local demo.

Use Docker Compose v2 with Linux containers. The multi-stage build uses Go 1.27.5 with CGO for SQLite, verifies the act 0.2.99 release checksum, and runs as a non-root user on Debian trixie. It supports Linux arm64 and amd64.

```sh
docker compose up -d --build
docker compose logs -f webhook
```

Open [the dashboard](http://127.0.0.1:8081/) and send the sample notification below to port 8080. Set `WEBHOOK_PORT` or `DASHBOARD_PORT` if another server is already using either port. The image listens on all interfaces inside the container, but Compose publishes both ports on localhost only.

The default webhook logs events without running jobs. Neither default service has access to the Docker socket. Both use the `history` volume for SQLite, separate from any native `runs.db`. Stop them with `docker compose down` to keep the volume.

### Run a trusted commit in Docker

Build the image with the command above first. The optional one-off runner needs access to the host Docker socket to start sibling containers. **This grants control of the Docker host.** Use a dedicated engine and trusted code only. Do not expose the runner publicly. The workflow container itself does not receive the socket.

Prepare a dedicated SSH directory outside the repository containing only a test identity and verified `known_hosts`. Ensure the container user (UID 10001) can read those files without making the private key public. Set `DOCKER_GID` to the socket group ID on the Docker host if it differs from 0.

```sh
docker compose run --rm \
  -v "$HOME/.ssh/backlog-ci:/home/runner/.ssh:ro" \
  runner run demo@demo.git.backlog.com:/DEMO/app.git main 0123456789abcdef0123456789abcdef01234567
```

Replace the SSH URL, branch, and SHA with your own. The runner shares its results with the dashboard. Use `docker --context orbstack compose` in place of `docker compose` if OrbStack is running but is not your selected Docker context.

## Try it locally

With Go 1.25.2 or later, run this command from the repository root.

```sh
go run .
```

In another terminal, simulate a Git push using the [Backlog event type](https://developer.nulab.com/ja/docs/backlog/api/2/get-recent-updates/) for a push (`12`).

```sh
curl -i http://127.0.0.1:8080/webhook \
  -H 'Content-Type: application/json' \
  -d '{
    "type": 12,
    "project": {"projectKey": "DEMO"},
    "content": {
      "repository": {"name": "app"},
      "change_type": "update",
      "ref": "refs/heads/feature/demo",
      "revisions": [{"rev": "abc123"}]
    }
  }'
```

Expect `204 No Content` in the second terminal and the following server log entry (SHA shortened for illustration).

```text
Git push received project="DEMO" repository="app" branch="feature/demo" commits=["abc123"]
```

Change `12` to `18` to simulate a pull request. The server returns 204 again and skips the log message.

Press Ctrl+C in the first terminal to stop the server.

See the [roadmap](docs/ROADMAP.md) for the next steps.

## Verify a local branch tip

To try the check with two real commits and a simulated notification, run `go test ./internal/ci -v -run TestVerifiedTip`. The test creates temporary Git repositories and needs no network access.

To enable verification in the server, point it at a local Git repository and specify the matching Backlog project and repository.

```sh
LOCAL_GIT_DIR=/absolute/path/to/app BACKLOG_PROJECT=DEMO BACKLOG_REPO=app go run .
```

Use full commit IDs in the notification. The server logs the current branch tip only if it appears in the reported commits. If the branch has advanced beyond those commits, the server skips verification. For a matching tip, the server makes a shallow clone in a temporary directory, checks out the verified commit, and removes the directory when the request ends. By default it stops there.

## Run a local workflow

Install Git, Docker and act (tested with 0.2.99). With a Docker engine running, try the integration test:

```sh
TEST_ACT=1 go test -p 1 ./internal/ci ./internal/executor -count=1 -v -run '^(TestVerifiedTip|TestMultipleWorkflows)$'
```

These tests use temporary repositories, simulate a push, and run a greeting and an intentional failure. The first run downloads the Node image. For OrbStack, set `DOCKER_HOST="unix://$HOME/.orbstack/run/docker.sock"` if needed.

To run workflows in the server, add `RUN_ACT=1` to the local repository command above. Commit this file as `.backlog/workflows/ci.yml` in the trusted test repository:

```yaml
name: Hello
on: push
jobs:
  hello:
    runs-on: ubuntu-latest
    steps:
      - run: echo "Hello Backlog Actions!"
```

The server waits for act, streams output to the server log, and records the exit code. The demo maps ubuntu-latest to node:26.15.1-trixie-slim and disables the Docker socket mount. This is not a sandbox for untrusted code. Do not expose this server through a tunnel.

## Multiple workflow files

Place trusted push workflows directly in `.backlog/workflows/`. For example:

```text
.backlog/workflows/
├── 01-lint.yml
├── 02-test.yaml
└── 03-build.yml
```

The runner invokes `act push` once per regular `.yml` or `.yaml` file in filename order. It ignores nested files and symlinks. All files share one checkout, a five-minute build deadline and one history entry. With multiple files, job titles include the filename.

A failure marks the whole run as failed. Later files still run while time remains. **Do not rely on filename order to gate a deployment.** Use job dependencies within one workflow for steps that require earlier success. A retry runs all files again.

## Filter workflows by branch

In `serve` and `serve-project`, the branch argument is the default trusted branch. To allow more exact names, set `BACKLOG_EXTRA_BRANCHES` to a comma-separated list without spaces. This applies to every repository served by the process. For example, with `WEBHOOK_TOKEN` set:

```sh
BACKLOG_EXTRA_BRANCHES=develop go run . serve demo@demo.git.backlog.com:/DEMO/app.git main
```

Each workflow can narrow that list. To test both branches, use:

```yaml
on:
  push:
    branches: [main, develop]
```

Use `branches: [main]` in a second file to run it only on main. A plain `on: push` matches every accepted branch. Branch lists support exact names, `*`, `**` and ordered exclusions such as `'!release/private/**'` using Go doublestar matching. Use `branches-ignore` instead of `branches` to exclude a list. This is a subset of GitHub Actions syntax. Path filtering is unsupported.

The receiver ignores unauthorized branches before checkout. After checkout, the runner skips nonmatching files and records a skipped run if none match. Manual runs and retries also evaluate the YAML against their selected branch.

## Run a trusted Backlog Git commit manually

Use an SSH key registered with Backlog and verify the Git host key before connecting. With Docker running and act installed, replace the sample URL and SHA with your own trusted repository and reviewed branch tip.

```sh
go run . run demo@demo.git.backlog.com:/DEMO/app.git main 0123456789abcdef0123456789abcdef01234567
```

This command runs once without starting the webhook server. It verifies the branch tip, clones the commit into a temporary directory, runs the workflow files if present, and removes the directory. A failed workflow returns a nonzero status. Include `actions/checkout@v7.0.1` before steps that need repository files. Only use this command with code you trust.

## Trigger a trusted build from a project webhook

The experimental `serve` mode listens only on 127.0.0.1:8080. Use a dedicated test environment and a branch where every contributor is trusted. Anyone who can change that branch can run code. The token protects the endpoint but does not prove Backlog sent a request.

```sh
export WEBHOOK_TOKEN="$(openssl rand -hex 32)"
go run . serve demo@demo.git.backlog.com:/DEMO/app.git main
```

This mode requires SSH access, Docker, and act. It runs workflows automatically without the local demo's `RUN_ACT` switch. Use a Backlog **project webhook** for Git pushes and optionally the PR events below. The target path is `/webhook/<token>`, with the generated token in place of the placeholder. Keep the URL secret and out of access logs. For external delivery, use HTTPS and an isolated runner. Do not expose a developer workstation to untrusted workflows.

To share one project webhook across repositories, append their trusted SSH URLs after the branch. For example, with the same token, start one server for both `app` and `web`:

```sh
go run . serve demo@demo.git.backlog.com:/DEMO/app.git main demo@demo.git.backlog.com:/DEMO/web.git
```

All URLs must use the same Backlog host and project key. Each repository must have a unique name. The branch applies to every repository. The receiver looks up the configured URL by repository name and ignores unlisted repositories. The worker records a skipped run if the selected commit has no workflow files.

The server accepts only matching project, repository and branch names. It returns HTTP 202 for a queued push, 204 for ignored events, and 503 when all eight waiting slots are full or storage fails. One worker verifies the current branch tip against the reported commit IDs before checkout. Both `serve` and `serve-project` commit jobs to SQLite before returning 202. Use a separate persistent `RUNS_DB` for each receiver and share it only with its dashboard.

On restart, the worker drains waiting jobs in order without needing a new webhook. It skips jobs outside the current repository and branch configuration or PR jobs without an API key. A job leaves the queue before verification. A crash after that point can interrupt it without automatic recovery. Repeated notifications can run the same commit again. Check the server output for the final result.

### Discover a whole project

Use this mode only if you trust everyone who can change the selected branch across **all repositories** in the project. Keep using `serve` for a fixed list.

Use a dedicated Backlog API key with minimal access. Keep it outside the repository. The examples read a private, single-line file (mode 600) into the environment for one command. Replace the example host and project key.

Preview the SSH URLs without starting a worker, cloning code or changing webhooks:

```sh
BACKLOG_API_KEY="$(cat ~/.config/backlog-actions/api-key)" go run . discover demo.backlog.com DEMO
```

After reviewing the list, set `WEBHOOK_TOKEN` as above and start the project receiver:

```sh
BACKLOG_API_KEY="$(cat ~/.config/backlog-actions/api-key)" go run . serve-project demo.backlog.com DEMO main
```

Each command makes a fresh [Backlog repository list request](https://developer.nulab.com/docs/backlog/api/2/get-list-of-git-repositories/). The receiver validates the project and SSH host. A matching push for an unknown repository triggers a fresh lookup. If the project now includes that repository, the same push enters the queue. Known names use the cached list. A missing name returns HTTP 204. An API failure returns HTTP 503 and preserves the previous list.

New repositories are automatically eligible for CI. Removed names can remain cached until the next successful refresh or restart. Restart to drop stale entries immediately. The receiver retains the API key in memory for refreshes. Empty or invalid responses stop startup. The API key is removed from the environment before invoking Git or act. SSH access is still required for checkout. Configure the project webhook separately.

## Pull request workflows

For a trusted same-repository PR from `develop` into `main`, enable pull request creation and update events on the project webhook. Both branches must be explicitly trusted. Keep the webhook token configured. Both receiver modes need `BACKLOG_API_KEY` for PRs. Without it, the fixed receiver ignores PR events.

```sh
BACKLOG_EXTRA_BRANCHES=develop BACKLOG_API_KEY="$(cat ~/.config/backlog-actions/api-key)" go run . serve-project demo.backlog.com DEMO main
```

```yaml
name: PR checks
on:
  pull_request:
    branches: [main]
    types: [opened, edited, synchronize]
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - run: echo "$GITHUB_HEAD_REF -> $GITHUB_BASE_REF"
```

Backlog creation (18) maps to `opened` and update (19) to `edited`. Include `edited` explicitly to run on edits. A plain `on: pull_request` runs on creation and synchronization. Branch filters apply to the destination. There is no merge simulation, comment posting or status reporting.

Keep Git push notifications enabled for synchronization. With an API key, each verified webhook push also queries the [open PR list](https://developer.nulab.com/docs/backlog/api/2/get-pull-request-list/). Each PR whose source matches the pushed branch and whose target is trusted gets a separate `synchronize` attempt after the push run, even if the push workflow fails. A workflow listening to both events can therefore run twice. The worker checks that the PR is still open and the pushed commit is still the branch tip. If the list request fails, the push run still proceeds and the receiver logs the lookup error. Manual runs and retries do not trigger this lookup.

The worker checks the [open PR and its branches](https://developer.nulab.com/docs/backlog/api/2/get-pull-request/) and tests the source branch tip at processing time, including that commit's workflow files. [act](https://nektosact.com/usage/) receives a minimal event with the action, number, head ref and SHA, and base ref. Retries reuse the saved event and commit without checking the current PR state.

## View run history

Upgrading an existing installation? Follow the [database upgrade notes](docs/DATABASE.md#upgrading-existing-history) before starting either process.

Build with CGO enabled and a C compiler installed for the SQLite driver. In a second terminal, from the same directory as the runner, start the local dashboard:

```sh
go run . dashboard
```

Open [the dashboard](http://127.0.0.1:8081/) and select a run to browse jobs and expand individual steps. Failed steps open automatically. The full log preserves the original order and is the default view when no act step markers are recognized. The dashboard uses Go HTML templates and CSS. Select any combination of **Space**, **Project** and **Repository**, then click **Filter**. Choose **Unknown** for missing metadata. Bookmark the resulting URL to reuse a filter. The dashboard shows the latest 100 matching runs and refreshes every three seconds while a displayed run is active. Refresh manually to discover new runs when idle.

On the native dashboard at `http://127.0.0.1:8081`, open a failed Backlog run and select **Re-run all jobs**. This creates a separate run and opens its log. Retries clone the original branch with its history and require the original SHA to remain on that branch. A matching active run blocks duplicate retries.

In [remote worker mode](docs/WORKER.md), retries go through the receiver’s queue. Only the worker needs checkout and Docker access.

In the default local mode, the dashboard process needs SSH access, Git, act and Docker. Keep it private and run only trusted workflows. Compose dashboards, local demo runs and older entries without a saved SSH URL have no retry button.

Remote claims reserve history before verification. In local mode, manual runs and automatic builds record history after verifying the branch tip. Local demo requests record history only with `RUN_ACT=1`. The runner and dashboard share `runs.db` in the working directory. To change it, set `RUNS_DB` to the same absolute path in both processes.

Logs are stored locally in plaintext, up to 1 MiB per run. Avoid printing secrets and keep port 8081 private. Records do not expire automatically. A process killed during a run can leave it marked as running.
