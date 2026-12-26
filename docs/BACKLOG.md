# Connect a Backlog Git repository

[Back to README](../README.md)

These examples run from the repository root in local execution mode. Use an isolated machine and trusted code. For execution on another host, follow the [separate worker guide](WORKER.md).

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

This mode requires SSH access, Docker, and act. It runs workflows automatically without the local demo's `RUN_ACT` switch. Use a Backlog **project webhook** for Git pushes and optionally [pull request events](WORKFLOWS.md#pull-request-workflows). The target path is `/webhook/<token>`, with the generated token in place of the placeholder. Keep the URL secret and out of access logs. For external delivery, use HTTPS and an isolated runner. Do not expose a developer workstation to untrusted workflows.

To share one project webhook across repositories, append their trusted SSH URLs after the branch. For example, with the same token, start one server for both `app` and `web`:

```sh
go run . serve demo@demo.git.backlog.com:/DEMO/app.git main demo@demo.git.backlog.com:/DEMO/web.git
```

All URLs must use the same Backlog host and project key. Each repository must have a unique name. The branch applies to every repository. The receiver looks up the configured URL by repository name and ignores unlisted repositories. The worker records a skipped run if the selected commit has no workflow files.

The server accepts only matching project, repository and branch names. It returns HTTP 202 for a queued push, 204 for ignored events, and 503 when all eight waiting slots are full or storage fails. One worker verifies the current branch tip against the reported commit IDs before checkout. Both `serve` and `serve-project` commit jobs to SQLite before returning 202. Use a separate persistent `RUNS_DB` for each receiver and share it only with its dashboard.

### Repeated deliveries

For 24 hours after acceptance, the receiver returns HTTP 204 for a duplicate
push or PR notification, even after restart or when the queue is full. It uses
the repository, event type and positive numeric top-level `id`. Without such an
ID it compares the entire JSON payload, ignoring whitespace and object key
order. In that case identical events cannot be distinguished and changed
fields can cause a new build. Use the dashboard for an intentional retry.

SQLite stores a digest and acceptance time in the same transaction as the job.
A 503 leaves the event eligible for redelivery. Expired receipts are removed
on the next successful enqueue. This applies to `serve` and `serve-project`,
including remote worker mode. The local demo listener has no delivery history.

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

See [branch filters and pull request workflows](WORKFLOWS.md) and [run history](DASHBOARD.md).
