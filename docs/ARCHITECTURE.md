# How Backlog Actions works

A developer pushes code to Backlog Git. Backlog Actions fetches the matching commit, runs the tests defined in `.backlog/workflows/`, and saves the result for the dashboard.

[What runs where](#what-runs-where) · [Follow a push](#follow-a-push) · [Find a missing run](#find-a-missing-run) · [Read the code](#read-the-code)

## What runs where

For separate processes, see the [remote worker diagram and protocol](WORKER.md). The diagram below shows the default in-process `serve` mode. The webhook receiver and the worker share one Go process. The dashboard runs separately and shares the SQLite file. On native localhost, it can also run retries directly. A retry uses the saved SSH URL and checks that the original commit still belongs to the branch.

```mermaid
flowchart TB
    dev["Developer"] -->|git push| git["Backlog Git"]
    git -->|Project webhook| receiver
    subgraph host["Runner machine"]
        subgraph serve["Go process · serve"]
            receiver["Webhook receiver · 8080"] --> queue["SQLite queue"]
            queue --> worker["One worker"]
        end
        worker -->|Fetch code over SSH| git
        worker -->|Run each workflow file| act["act"]
        act -->|Start jobs| docker["Docker containers"]
        worker -->|Save status and logs| db[("SQLite · runs.db")]
        db -->|Read runs| dashboard["Dashboard · 8081"]
    end
    dashboard -->|HTML| browser["Browser"]
```

- **Webhook** is the message Backlog sends when a push happens. It contains commit IDs. The worker downloads the code separately.
- **act** reads one workflow file per invocation and asks Docker to run the steps. The worker captures the output and exit code.
- **[SQLite](DATABASE.md)** keeps the run history after the worker stops. The dashboard can show a saved run even when the worker is offline.

> **Which mode am I running?** By default, `docker compose up --build` starts a notification logger and the dashboard. Automatic builds require [serve mode](BACKLOG.md#trigger-a-trusted-build-from-a-project-webhook). A [manual run](BACKLOG.md#run-a-trusted-backlog-git-commit-manually) starts at commit verification and bypasses the queue.

## Follow a push

One project webhook can cover several trusted repositories. The receiver maps the repository name to an SSH URL configured at startup. In `serve-project` mode the runner loads the list from the Backlog API at startup and refreshes it when an authenticated push matches the project and branch but names an unknown repository. Only a validated API result can add an SSH URL. The fixed list in `serve` never changes. All repositories share a branch filter and a single worker.

For [PR workflows](WORKFLOWS.md#pull-request-workflows), the same queue accepts creation and update notifications for trusted source and target branches. The worker verifies the open PR via API, resolves the source tip over Git and runs `act pull_request`. With an API key, a verified push also triggers a lookup for open PRs. The worker runs the push first, then rechecks each matching PR and its source SHA before running the PR workflow.

```mermaid
flowchart TD
    A[Verified push] --> B[Find open PRs for the source branch]
    B --> C[Run push workflows]
    C --> D{Matching PR with trusted target?}
    D -->|No| E[Done]
    D -->|For each| F{Still open and same tip?}
    F -->|Yes| G[Run pull_request synchronize]
    F -->|No| H[Skip stale check]
```

The sequence below covers Git pushes.

Suppose you push two commits, `a1b2c3d` and `e4f5a6b`, to `main`. Git reports that `main` now points to `e4f5a6b`. The worker builds that commit once, regardless of the order in the notification.

```mermaid
sequenceDiagram
    actor Dev as Developer
    participant Git as Backlog Git
    participant API as Receiver
    participant CI as Worker
    participant DB as SQLite
    participant Job as act + Docker
    Dev->>Git: Push two commits to main
    Git->>API: POST push notification
    API->>API: Check token, project, repository and branch
    API->>CI: Queue both commit IDs as one job
    API-->>Git: HTTP 202 Accepted
    CI->>Git: Ask which commit main points to
    Git-->>CI: e4f5a6b
    CI->>DB: Create a running entry
    CI->>Git: Shallow clone and check out e4f5a6b
    CI->>Job: Run each workflow file
    Job-->>CI: Output and exit code
    CI->>CI: Remove temporary checkout
    CI->>DB: Save final logs and status
```

**HTTP 202 means the job is waiting or ready to run.** To see whether the tests passed, open [the local dashboard](http://127.0.0.1:8081/) and select the run. The page refreshes every three seconds while a displayed run is active. Refresh an idle page manually to discover new runs.

## Find a missing run

A run appears in SQLite only after the worker verifies the commit. This is why a webhook can be accepted without a new row appearing on the dashboard.

```mermaid
flowchart TD
    A["Push notification"] --> B{"Valid URL token?"}
    B -->|No| C["404 · Reject request"]
    B -->|Yes| D{"Matching branch push with commits?"}
    D -->|No| E["204 · Ignore event"]
    D -->|Yes| P{"Already accepted within 24 hours?"}
    P -->|Yes| E
    P -->|No| F{"Saved to queue?"}
    F -->|No| G["503 · Full or storage error"]
    F -->|Yes| H["202 · Queue one job"]
    H --> I{"Current branch tip in notification?"}
    I -->|No| J["Skip before creating a run"]
    I -->|Yes| K["Record running and check out code"]
    K -->|Checkout error| L["Failed"]
    K -->|Checkout OK| M{"Any workflows match this push?"}
    M -->|No| N["Skipped"]
    M -->|Yes| O["Run files in filename order"]
    O -->|All exit codes zero| P["Passed"]
    O -->|Error| L
```

- **No row** — Check the receiver and worker logs. A newer push may have moved the branch, or SSH verification may have failed. Malformed requests can also return HTTP 400.
- **Skipped** — The commit was verified, but no workflow files were found or none matched the branch.
- **Failed** — Open the run to inspect the checkout error or workflow output. SQLite retains the first 1 MiB of each log.

In local mode the queue holds eight waiting jobs and runs one at a time. The [worker](../internal/ci/queue.go) drains waiting jobs on startup and removes each job before verification. Interrupted builds are not replayed. The receiver [deduplicates deliveries](BACKLOG.md#repeated-deliveries) for 24 hours.

## Project layout

- `main.go` selects the command and listening address.
- `internal/ci/` handles webhooks, the queue, commit verification and run recording.
- `internal/executor/` checks out verified commits, filters workflow files and runs act.
- `internal/history/` stores run status and logs in SQLite.
- `internal/dashboard/` serves the run list and log detail page.
- `docs/` contains the architecture diagrams and development roadmap.

Tests live next to the code they cover. Run the suite with `go test ./...`.

## Read the code

Start at [main.go](../main.go), then follow one responsibility at a time.

| Question | Source |
| --- | --- |
| What fields does a push contain? | [webhook.go](../internal/ci/webhook.go) |
| Which notifications get queued? | [remote.go](../internal/ci/remote.go) |
| Which commit gets checked out? | [git.go](../internal/ci/git.go) |
| How are logs and status recorded? | [run.go](../internal/ci/run.go) |
| How are workspaces created and cleaned up? | [executor.go](../internal/executor/executor.go) |
| How are retries checked out? | [checkout.go](../internal/executor/checkout.go) |
| How does Go start act? | [workflow.go](../internal/executor/workflow.go) |
| Where are logs and statuses saved? | [history.go](../internal/history/history.go) |
| How does the browser display them? | [dashboard.go](../internal/dashboard/dashboard.go) and [dashboard.html](../internal/dashboard/dashboard.html) |

## Deployment boundaries

Use a trusted branch and a dedicated runner. Anyone who can change the workflow can influence what executes. Keep the webhook URL secret and the dashboard private. In [Compose](../compose.yml), only the optional runner mounts the host Docker socket. That socket grants control of the Docker host.

The native processes share `runs.db` when started in the same directory. Compose uses a separate volume at `/data`. If the dashboard looks empty, check that both processes use the same database.

[Setup instructions](../README.md) · [Roadmap](ROADMAP.md)
