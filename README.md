<img src="internal/dashboard/favicon.svg" alt="" width="80" height="80">

# backlog-actions

backlog-actions is a self-hosted CI tool for Backlog Git. When you push code, it runs workflows from `.backlog/workflows/` using [act](https://github.com/nektos/act) and Docker. Open the dashboard to see which commit ran, whether it passed, and the logs for each step.

**Unofficial technology preview.** Nulab does not provide or support this independent project. It supports a [subset of GitHub Actions workflow syntax](docs/WORKFLOWS.md) and is intended for isolated testing only.

> [!WARNING]
> Use a dedicated test machine and trusted code only. Workflows and dependencies can execute arbitrary commands. The worker controls its Docker host. Keep production credentials off the machine. The demo webhook and dashboard have no built-in authentication. Keep them private. Read the [production risks](docs/PRODUCTION.md) before testing.
>
> **Jobs run offline by default.** With `JOB_NETWORK=bridge`, workflows and package install scripts can send data outside your network and may reach the Docker host, internal services and cloud credentials via instance metadata. Keep `none` unless you have [verified firewall rules on the worker](deploy/compose/README.md#job-networking).

See [supported workflows](docs/WORKFLOWS.md#supported-workflows) and [optional setup actions for Node, Python and Go](docs/WORKFLOWS.md#approved-javascript-actions) before upgrading.

## Demo

![Backlog Git push results in the dashboard, from the run list to individual step logs](docs/images/demo.gif)

[Static screenshot](docs/images/dashboard.png) · [MIT license](LICENSE)

*Recorded run data with anonymized space, project, branch and commit identifiers.*

## Try the local demo

From the repository root, start the webhook logger and dashboard with Docker Compose v2.

```sh
docker compose up -d --build
docker compose logs -f webhook
```

[Send a sample push](docs/LOCAL.md#send-a-sample-push) and check the terminal for the event. The demo logs notifications without running jobs. Open the [dashboard](http://127.0.0.1:8081/) to view recorded runs. Stop the stack with `docker compose down`.

## Guides

| Task | Guide |
| --- | --- |
| Try a workflow locally | [Local testing](docs/LOCAL.md) |
| Install on separate hosts | [Release bundle](deploy/compose/INSTALL.md) · [Compose setup](deploy/compose/README.md) · [Native binaries](docs/BINARIES.md) |
| Connect Backlog Git | [Manual runs and webhooks](docs/BACKLOG.md) · [Separate worker](docs/WORKER.md) |
| Configure CI | [Workflow files, branch filters and pull requests](docs/WORKFLOWS.md) |
| Inspect results | [Dashboard, logs and retries](docs/DASHBOARD.md) |

[Architecture and project layout](docs/ARCHITECTURE.md) · [Database schema](docs/DATABASE.md) · [Roadmap](docs/ROADMAP.md)
