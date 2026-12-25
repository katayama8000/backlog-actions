# Local testing

[Back to README](../README.md)

Run commands from the repository root. Choose Docker Compose or Go to start the demo, then [send a sample push](#send-a-sample-push). Keep this unauthenticated demo on localhost.

## Run with Docker Compose

For automatic push builds on separate hosts, follow the [self-hosted Compose guide](../deploy/compose/README.md). Run `make help` at the repository root for development commands and [Compose shortcuts](../deploy/compose/README.md#make-shortcuts). The root Compose file below starts the local demo.

Use Docker Compose v2 with Linux containers. The multi-stage build uses Go 1.27.5 with CGO for SQLite, verifies the act 0.2.99 release checksum, and runs as a non-root user on Debian trixie. It supports Linux arm64 and amd64.

```sh
docker compose up -d --build
docker compose logs -f webhook
```

Open [the dashboard](http://127.0.0.1:8081/) and send a [sample notification](#send-a-sample-push) to port 8080. Set `WEBHOOK_PORT` or `DASHBOARD_PORT` if another server is already using either port. The image listens on all interfaces inside the container, but Compose publishes both ports on localhost only.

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

## Start the demo with Go

With Go 1.25.2 or later, run this command from the repository root.

```sh
go run .
```

## Send a sample push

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

Stop the Go server with Ctrl+C. For Compose, stop following the logs with Ctrl+C and run `docker compose down`.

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

Next, see [workflow files and branch filters](WORKFLOWS.md) or [connect a Backlog repository](BACKLOG.md).
