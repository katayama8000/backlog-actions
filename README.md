# backlog-actions

A small Go prototype for running CI on Backlog Git. The goal is to run workflows from `.backlog/workflows/` on each push.

Today, the server listens on localhost and logs Git pushes from Backlog project webhooks. It has no authentication and does not run workflows yet. Keep it local while testing.

## Try it locally

With Go 1.25.2 or later, run this command from the repository root.

```sh
go run .
```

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

Press Ctrl+C in the first terminal to stop the server.

See the [roadmap](ROADMAP.md) for the next steps.
