# Run history and retries

[Back to README](../README.md)

The dashboard has no built-in authentication. Keep it private. The [Compose demo](LOCAL.md#run-with-docker-compose) starts the dashboard automatically. For the native dashboard, use the instructions below.

## Start the native dashboard

Upgrading an existing installation? Follow the [database upgrade notes](DATABASE.md#upgrading-existing-history) before starting either process.

Build with CGO enabled and a C compiler installed for the SQLite driver. In a second terminal, from the same directory as the runner, start the local dashboard:

```sh
go run . dashboard
```

## Browse runs and logs

Open [the dashboard](http://127.0.0.1:8081/) and select a run to browse jobs and expand individual steps. Failed steps open automatically. The full log preserves the original order and is the default view when no act step markers are recognized. The dashboard uses Go HTML templates and CSS. Select any combination of **Space**, **Project** and **Repository**, then click **Filter**. Choose **Unknown** for missing metadata. Bookmark the resulting URL to reuse a filter. The dashboard shows the latest 100 matching runs and refreshes every three seconds while a displayed run is active. Refresh manually to discover new runs when idle.

## Retry a failed run

On the native dashboard at `http://127.0.0.1:8081`, open a failed Backlog run and select **Re-run all jobs**. This creates a separate run and opens its log. Retries clone the original branch with its history and require the original SHA to remain on that branch. A matching active run blocks duplicate retries.

In [remote worker mode](WORKER.md), retries go through the receiver’s queue. Only the worker needs checkout and Docker access.

In the default local mode, the dashboard process needs SSH access, Git, act and Docker. Keep it private and run only trusted workflows. Compose dashboards, local demo runs and older entries without a saved SSH URL have no retry button.

## Storage and retention

Remote claims reserve history before verification. In local mode, manual runs and automatic builds record history after verifying the branch tip. Local demo requests record history only with `RUN_ACT=1`. The runner and dashboard share `runs.db` in the working directory. To change it, set `RUNS_DB` to the same absolute path in both processes.

Logs are stored locally in plaintext, up to 1 MiB per run. Avoid printing secrets and keep port 8081 private. Records do not expire automatically. A process killed during a run can leave it marked as running.
