<img src="internal/dashboard/favicon.svg" alt="" width="80" height="80">

# backlog-actions

**個人開発の非公式プロジェクトです。株式会社ヌーラボが提供・サポートする Backlog の公式機能ではありません。**

Backlog Git への push をきっかけに、自分の環境でテストを実行し、結果とログをブラウザで確認できる CI ツールです。現在は技術プレビューです。信頼できるリポジトリを隔離した検証環境でのみお試しください。本番環境での利用は推奨していません。

**Unofficial technology preview.** This independent project is not provided or supported by Nulab. It runs workflows from `.backlog/workflows/` on Backlog Git pushes using [act](https://github.com/nektos/act) and Docker. A local dashboard shows the commit, status and logs for each run. Workflow compatibility is limited to the supported subset.

> [!WARNING]
> Use a dedicated test machine and trusted code only. Workflows and dependencies can execute arbitrary commands. The worker controls its Docker host. Keep production credentials off the machine. The demo webhook and dashboard have no built-in authentication. Keep them private. Read the [production risks](docs/PRODUCTION.md) before testing.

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
