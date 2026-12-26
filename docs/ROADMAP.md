# Roadmap

The next milestone is a self-hosted pilot for one customer, one trusted Backlog project and an explicit list of repositories and branches. A customer should be able to install a tagged release, push a commit, inspect the result and retry a failure without building from source. Keep production credentials, deployments and untrusted contributions out of the pilot.

**Today** the default [Compose stack](../compose.yml) logs pushes. The optional [remote worker](WORKER.md) handles builds and retries outside the receiver. Local execution remains the default on a fresh database. The stages below are planned work. See [production risks and release tests](PRODUCTION.md) for verification details.

## 1. Separate the server and worker

- [x] Store accepted webhook jobs in SQLite before returning HTTP 202 and resume waiting jobs on restart.
- [ ] Keep the current branch-tip policy and record stale pushes as skipped.
- [x] Deduplicate repeated deliveries for 24 hours without suppressing distinct PR events or intentional retries.
- [x] Let a separate worker claim jobs over an authenticated outbound HTTPS connection and report logs and results. Keep SQLite on the server. Use expiring leases and reject late results from previous attempts.
- [x] Route pushes, PR events and dashboard retries through the same queue in remote mode.
- [ ] Verify deployment on a dedicated VM. Keep Docker access and checkout keys off the server. Give the worker a read-only checkout identity and keep it outside job containers.
- [x] Separate execution from queue handling behind a Go interface for running a job, streaming logs and cancelling execution. Start with the existing act and Docker implementation.

**Done when** a failed push can be retried at its original SHA with no Docker socket on the server. Restart the server after acceptance, stop a worker mid-run and replay a delivery. Verify each attempt reaches a visible outcome without silently duplicating work.

## 2. Ship a repeatable Compose installation

- [x] Automate tagged GHCR image builds for Linux amd64 and arm64 and package a digest-pinned Compose bundle.
- [ ] Verify the first tagged release and customer pull access from clean hosts.
- [x] Provide [server and worker Compose configurations](../deploy/compose/README.md), example environment files, startup validation, health checks and restart policies.
- [x] Document how to provision the dedicated VM, pair the worker, configure SSH and verified host keys, persist history and register the HTTPS project webhook. Keep the local demo separate.
- [ ] Require dashboard authentication, restrict retries to authorized users and expose only the token-protected webhook to Backlog. Document token rotation and keep webhook URLs out of access logs.

**Done when** a tester can follow the guide on clean hosts using released images, see a real push in the dashboard, retry a failure and restart the stack without losing history. Verify unauthenticated dashboard requests and invalid webhook tokens are rejected.

## 3. Verify isolation before the customer pilot

A dedicated worker VM separates execution from the server. Jobs on a reused VM still share infrastructure. Treat everyone who can change a permitted branch, including a PR source branch, as trusted.

- [ ] Limit CPU, memory, disk and runtime. Restrict job traffic to required destinations and block access to internal services and cloud instance metadata.
- [ ] Test with dummy credentials that jobs cannot read checkout keys, other workspaces or the Docker socket. Verify cleanup after cancellation, timeout and worker restart.
- [ ] Redact secrets before storing logs, set retention limits and monitor disk space and stuck jobs. Document how to stop intake, revoke credentials, back up SQLite, restore and roll back an upgrade.
- [ ] Publish tested workflow features and runner images. Run representative customer workflows, including failures and timeouts.

**Done when** stages 1–3 pass on the proposed customer topology, including a restore on a clean host. Keep the pilot restricted to trusted code even after these checks pass.

## After the pilot

- [ ] Report results to Backlog. Comment with the commit SHA and result on the matching open PR. Skip unrelated runs and avoid duplicate comments.
- [ ] Add scoped workflow secrets and verify access controls and masking across runs, retries and backups.
- [ ] Before supporting untrusted code, demonstrate disposable per-job isolation. Evaluate one EC2 VM per job as a way to retain act and Docker. Compare Kubernetes Jobs with a configured sandbox runtime and network policies. Require the same isolation and cleanup tests for each backend.
- [ ] Evaluate Fargate separately. The current executor needs a Docker daemon, and [Fargate restricts privileged containers](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/fargate-security-considerations.html). Prototype workflow execution without a local Docker daemon before committing to support.

Neither AWS nor Kubernetes is required for the pilot. Additional backends are candidates, not supported deployment options.

## Completed prototype milestones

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
- [x] **4c. Run multiple workflow files.** Execute top-level YAML files in order and combine the results in one run.
- [x] **4d. Filter workflows by branch.** Apply push branch filters within the trusted branch list.
- [x] **4e. Handle PR creation and edits.** Test the source tip with `act pull_request`. Verified with mock notifications and Docker.
- [x] **4f. Synchronize PR checks.** Match verified Git pushes to open PRs and run checks on the same commit. Tested with a simulated PR and Docker.
- [x] **6. Show workflow run history.** List recent runs with their status, branch, commit SHA, start time, and duration.
- [x] **7a. Show run details and logs.** Store logs in SQLite and refresh the detail page every three seconds during a run.
- [x] **7b. Group logs by job and step.** Add navigation for longer workflows.
- [x] **7c. Re-run all jobs.** Retry a failed Backlog run at its original commit from the native dashboard.
- [x] **7d. Filter runs.** Search history by space, project and repository.
