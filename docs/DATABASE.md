# SQLite schema

Each attempt gets one row in `runs`. When the runner knows the Backlog SSH URL, it also saves a row in `sources` so the dashboard can retry a failed attempt.

The runner and dashboard share `runs.db` in the working directory by default. Set `RUNS_DB` to the same absolute path in both processes to use another file. [history.Open](../internal/history/history.go) creates missing tables at startup.

## Waiting jobs

The standalone `jobs` table stores an integer primary key (`id`) for FIFO order and a JSON text `payload` with the SSH URL, branch, reported commits and optional PR metadata. Credentials are read from the receiver configuration. Remote dashboard retries include a reserved run ID and appear as `queued`. Other waiting jobs have no run yet. The local worker deletes the oldest row atomically before verification.

In [remote mode](WORKER.md), a singleton `worker_state` row persists the mode even when idle. Claiming a job removes its queue entry and saves the lease, expiry, run ID and payload in the same transaction. The SHA stays empty until verification for new runs. The started flag guards against duplicate starts. Completion or expiry clears the assignment and retains the mode marker.

Use one receiver per database. Pause deliveries and drain the queue before backing up. Restoring a backup with queued jobs can replay those deliveries.

## Upgrading existing history

Stop older processes before upgrading the runner and dashboard together. Back up `runs.db` first. On first open, the [schema migration](../internal/history/schema.go) splits the old `repo` label into `project` and `repository` in one transaction. A matching saved SSH URL supplies the space ID. A label without a slash stays intact in `repository`. Run IDs, logs and results stay unchanged.

The dashboard shows `demo/DEMO/app` when all three fields are known and omits missing fields. Older binaries expect the removed `repo` column.

## Relationships

```mermaid
erDiagram
    runs ||--o| sources : "has an optional source"
    runs ||--o| pull_requests : "records PR context"
    pull_requests {
        INTEGER run_id PK
        INTEGER number
        TEXT base
        TEXT action
    }
    runs {
        INTEGER id PK
        TEXT space
        TEXT project
        TEXT repository
        TEXT branch
        TEXT sha
        INTEGER started
        INTEGER finished
        TEXT status
        TEXT output
    }
    sources {
        INTEGER run_id PK
        TEXT url
    }
```

The application pairs `sources.run_id` with `runs.id`. The primary key limits each run to one source. SQLite has no foreign key constraint on this relationship.

## Columns

| Column | Meaning |
| --- | --- |
| `runs.id` | SQLite-generated run number shown in the dashboard. |
| `runs.space` | Backlog space ID from the SSH host, such as `demo`. Empty when unknown. |
| `runs.project` | Backlog project key, such as `DEMO`. |
| `runs.repository` | Repository name within the project, such as `app`. |
| `runs.branch` | Branch name, such as `main`. |
| `runs.sha` | Full commit SHA selected for this attempt. |
| `runs.started` | Start time in Unix milliseconds. |
| `runs.finished` | End time in Unix milliseconds. Stays `NULL` until the runner records completion. |
| `runs.status` | The runner starts with `running` and finishes with `passed`, `failed`, or `skipped` (no matching workflow files). |
| `runs.output` | Combined log, initially empty. The runner keeps the first 1 MiB and appends a marker when the limit is reached. |
| `sources.run_id` | ID of the attempt that uses this source. |
| `sources.url` | Backlog SSH clone URL, such as `demo@demo.git.backlog.com:/DEMO/app.git`. |

The [dashboard](../internal/dashboard/logs.go) groups the stored log into jobs and steps when you open a run. Both views use the same log.

For PR runs, `pull_requests.run_id` links the attempt to its repository-local PR number, target branch (`base`) and event action. The source branch and commit remain in `runs`. Retries copy this context into a new row.

## What happens on retry?

[Retry](../internal/ci/retry.go) requires a failed run with a saved source. It rejects a retry if the same space, project, repository, branch and SHA already have a running attempt.

For example, retrying run #12 might create run #13. The new attempt copies the repository, branch, SHA and SSH URL in one transaction. It gets its own timestamps, status and log. Run #12 keeps its original result. The schema does not store a parent run ID.

## Table definitions

```sql
CREATE TABLE IF NOT EXISTS runs (
    id       INTEGER PRIMARY KEY,
    space    TEXT NOT NULL DEFAULT '',
    project  TEXT NOT NULL DEFAULT '',
    repository TEXT,
    branch   TEXT,
    sha      TEXT,
    started  INTEGER,
    finished INTEGER,
    status   TEXT,
    output   TEXT DEFAULT ''
);

CREATE TABLE IF NOT EXISTS sources (
    run_id INTEGER PRIMARY KEY,
    url    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pull_requests (
    run_id INTEGER PRIMARY KEY,
    number INTEGER NOT NULL,
    base   TEXT NOT NULL,
    action TEXT NOT NULL
);
```
