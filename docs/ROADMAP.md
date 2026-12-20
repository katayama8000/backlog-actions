# Roadmap

The first milestone is to run a simple workflow on a push to a trusted Backlog Git repository and see the result in the server log.

- [x] **1. Receive a webhook.** Accept a simulated Backlog project webhook at `POST /webhook` and log Git pushes.
- [x] **2a. Read push notifications.** Log the project, repository, branch, and reported commit SHAs. Skip branch deletions and tags.
- [x] **2b. Verify the branch tip locally.** Match the current Git ref against reported commits in either order and skip stale notifications.
- [x] **2c. Verify a live Backlog push.** A single push with two commits triggered the workflow automatically. The runner matched the branch tip to a reported SHA, checked it out, and verified a file from the push in Docker.
- [x] **3a. Check out a local commit.** Use a fresh shallow clone for each matching push and remove it after the request.
- [x] **3b. Run a Backlog Git commit manually.** Verify and check out a trusted branch tip over SSH and run its workflow.
- [x] **3c. Automate checkout from a webhook.** Check the URL token and configured repository and branch, then queue a verified checkout and workflow run. Verified with both simulated and real push notifications.
- [x] **3d. Route project pushes.** Use one webhook for multiple explicitly configured repositories on the same host, project and branch. Tested with simulated pushes.
- [x] **3e. Discover project repositories.** Preview SSH URLs with `discover` or load them at startup with `serve-project`.
- [x] **3f. Discover new repositories on push.** Refresh the project list on a cache miss and queue the triggering push if the repository is confirmed.
- [x] **4a. Run a trusted workflow locally.** Use [act](https://github.com/nektos/act) with Docker to execute `.backlog/workflows/ci.yml`. Start with a single `echo` step. Capture the logs and exit code.

- [ ] **4b. Isolate the runner** before accepting external triggers.
- [x] **4c. Run multiple workflow files.** Execute top-level YAML files in order and combine the results in one run.

- [x] **4d. Filter workflows by branch.** Apply push branch filters within the trusted branch list.

- [x] **4e. Handle PR creation and edits.** Test the source tip with `act pull_request`. Verified with mock notifications and Docker.
- [x] **4f. Synchronize PR checks.** Match verified Git pushes to open PRs and run checks on the same commit. Tested with a simulated PR and Docker.

## After the first successful run

- [ ] **5. Report results to Backlog.** Find the open pull request for the pushed branch and post a comment with the commit SHA and build result. Skip commenting if no pull request matches.

## Web dashboard

- [x] **6. Show workflow run history.** List recent runs with their status, branch, commit SHA, start time, and duration.
- [x] **7a. Show run details and logs.** Store logs in SQLite and refresh the detail page every three seconds during a run.
- [x] **7b. Group logs by job and step.** Add navigation for longer workflows.
- [x] **7c. Re-run all jobs.** Retry a failed Backlog run at its original commit from the native dashboard.
- [x] **7d. Filter runs.** Search history by space, project and repository.
