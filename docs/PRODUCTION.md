# What makes a production release difficult?

**Keep this prototype on an isolated machine with trusted contributors.** A push can execute repository code, including bundled dependencies. A successful demo proves that a workflow runs. It does not establish who can read its logs, what the code can reach, or what happens when the worker crashes.

The [roadmap](ROADMAP.md) tracks features. This document describes failure scenarios and the evidence needed to release a shared service. The controls below are proposals.

## 1. A workflow runs with too much access

The [worker](../internal/executor/workflow.go) uses Docker through act. It disables the default job socket mount, but the runner itself still controls Docker. In default local mode the native dashboard also starts retries directly. [Remote mode](WORKER.md) routes both through the worker. Moving only the webhook worker to an isolated host would leave a second execution path.

- Run pushes and retries through the same worker boundary. Give each job a disposable environment with CPU, memory, disk and execution limits. Keep the dashboard, history database and long-lived SSH credentials outside that environment.
- Restrict network access and third-party actions. Use a read-only checkout identity scoped to the repository. Keep credentials out of the workspace.
- **Release test** — Run a controlled job with dummy credentials in a test environment. Verify that it cannot read another job's files, reach the host Docker socket or access internal services. Cancel it and verify that no containers or credentials remain.

See [Docker Engine security](https://docs.docker.com/engine/security/).

## 2. Someone triggers a build or reads another project's logs

The webhook token is in the URL. It can leak through access logs. Matching the current Git tip prevents many stale builds, but a valid delivery can still be replayed. The local dashboard has no user accounts. Its origin check on retries cannot establish project membership.

- Bind each token to a space, project, approved repositories and branches. Redact URLs, rotate tokens and rate-limit requests. Keep the unauthenticated demo endpoint private.
- Authenticate users and enforce repository access on every list, filter, detail and retry request. Separate permission to view logs from permission to run code.
- **Release test** — Use two spaces with identical project keys and repository names. Verify that a user from one cannot discover, open or retry the other's runs, even with a known run ID. Revoke access and repeat.

## 3. An accepted build disappears or runs twice

[Serve mode](../internal/ci/remote.go) returns HTTP 202 after committing to an eight-slot SQLite queue. Waiting jobs survive restart. A crash after dequeue can still lose work. A later push can advance the branch before verification. The receiver [deduplicates deliveries](BACKLOG.md#repeated-deliveries) for 24 hours. In local mode a crash during execution can leave a run marked running indefinitely. In remote mode expiry marks it failed without replay.

- Decide whether every push or only the latest branch tip should run. Record the delivery and intended revision durably before acknowledging it. Make intentional retries distinct from duplicate deliveries.
- Recover abandoned jobs using worker leases. Bound retries and show why a build was skipped, interrupted or rejected. Limit each project's share of worker capacity.
- **Release test** — Restart immediately after acceptance and again during execution. Replay a delivery and send two rapid pushes. Verify the expected number of attempts and a final outcome for each delivery.

## 4. A workflow behaves differently from GitHub Actions

Offline jobs use a slim Node image for `ubuntu-latest`. Bridge jobs use an Ubuntu 24.04 tools image. [Approved JavaScript actions](WORKFLOWS.md#approved-javascript-actions) require the worker to fetch code from GitHub. The toolchain differs from a GitHub-hosted runner. [act documents compatibility gaps](https://nektosact.com/not_supported.html), including ignored concurrency and job permissions. The five-minute Go timeout covers the whole build. The dashboard also depends on text markers in act output.

- Publish a tested subset of workflow syntax and runner images. Reject unsupported controls that users might rely on for safety. Pin and test runner upgrades.
- **Release test** — Run representative customer workflows against proposed versions. Check failure, timeout, cleanup and log display. Keep the original log readable when grouping fails.

## 5. Logs leak secrets or storage fills up

[SQLite](DATABASE.md) stores the first MiB of each log in plaintext plus a limit marker. A per-run cap still allows unlimited total growth. Backups contain the same sensitive data. The dashboard and receiver share a local file.

- Redact secrets before writing logs. Configure [log retention](../deploy/compose/README.md#cleanup-and-log-retention) and set separate deletion rules for backups. Monitor disk usage, queue age, stuck runs and worker failures.
- Measure concurrent writes and dashboard latency at the expected load before changing databases. Document who handles incidents and how to stop new jobs, revoke access and restore service.
- **Release test** — Check that a dummy secret stays out of stored output. Simulate low disk space, restore a backup on a clean host and rehearse a rollback after a schema change.

## First release decision

Start with a single trusted project on dedicated infrastructure. Require demonstrated isolation, access checks and recovery before adding teams. Expand repository access explicitly after reviewing who can change workflows. Keep automatic deployments and production credentials out of the pilot.

## Check default job isolation

On a disposable test host with Go, act and Docker, run the following from the repository root. If your Docker client uses a named context, set DOCKER_HOST to its local Unix socket before starting the test. The test uses a temporary home directory.

```sh
TEST_ACT=1 go test -count=1 -v ./internal/executor -run '^TestJobIsolation$'
```

The test runs a fixed push workflow through the executor. It requires a Docker host with cgroup v2 and swap accounting. Inside the job it checks that the CPU quota equals twice the period, the memory ceiling is 2,147,483,648 bytes and the swap allowance is zero. It reads a control file from checkout and checks that a dummy SSH key, a worker token file, a sibling workspace marker and common Docker sockets are absent at the tested paths. It also checks that worker token variables, SSH_AUTH_SOCK and DOCKER_HOST are empty inside the job.

This passed locally on OrbStack with Docker Engine 29.8.2 and act 0.2.99. It covers the default job configuration only. It does not exercise the deployed Compose worker, enforce restrictions on workflow options, test network access or verify cleanup after interruption. Repeat on the target worker VM and complete the [pilot checks](ROADMAP.md#3-verify-isolation-before-the-customer-pilot) before onboarding customers. Continue to require trusted code.

## Check offline job networking

By default, local runs, retries and remote workers use [Docker's none network](https://docs.docker.com/engine/network/drivers/none/) through act. With [bridge networking](../deploy/compose/README.md#job-networking), operators must enforce destination restrictions outside the application. The [workflow policy](WORKFLOWS.md#supported-workflows) limits what a repository can ask act to launch. Keep act and Docker configuration under operator control on a dedicated worker.

On a disposable Linux Docker host or OrbStack with host networking available, use the same prerequisites as above and the Docker CLI. Point Docker and act at the same local daemon.

```sh
TEST_ACT=1 go test -count=1 -v ./internal/executor -run '^TestJobNetwork$'
```

The test starts a temporary listener on Docker host loopback. A host-network control container must receive the expected random response before and after the job. The job must see only the loopback interface and get a connection refusal. UDP socket setup checks for routes to representative private, link-local and documentation addresses without sending datagrams. No live internal service or metadata endpoint is queried.

With act 0.2.99 and Docker Engine 29.8.2 on OrbStack, the original job reached the listener. Bridge mode separated loopback but left a network interface. Offline mode passed both the listener and route checks. Repeat on the target worker VM. Git checkout, image pulls, logs and worker API traffic remain outside the job network. Restrict the host separately with infrastructure policies, including metadata restrictions. This does not establish a sandbox for hostile code.
