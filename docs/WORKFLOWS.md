# Workflow files and event filters

[Back to README](../README.md)

Start with a [local workflow](LOCAL.md#run-a-local-workflow). For automatic builds, [configure a project webhook](BACKLOG.md#trigger-a-trusted-build-from-a-project-webhook) and set `WEBHOOK_TOKEN` before using the examples below. Run commands from the repository root.

## Job limits

Each job container gets at most **two CPUs’ worth of execution time and 2 GiB of memory**, with swap disabled. CPU-heavy steps can take longer and the kernel may kill processes that exceed the memory limit. These limits are fixed by the executor for local runs, remote workers and retries. Workflows cannot raise them.

Parallel jobs each get their own allowance. Size the worker for their combined load plus Git, act and Docker. Disk usage and total worker memory are separate concerns. [Verify the effective limits](PRODUCTION.md#check-default-job-isolation) on your Docker host before use.

## Supported workflows

By default, job containers have loopback only. Git checkout and Docker image acquisition still require worker access. With [bridge networking](../deploy/compose/README.md#job-networking) enabled, a worker provides Node, Python in a virtual environment, Go and curl. For example:

```yaml
on: push
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: npm ci
      - run: npm test
      - run: npm run build
```

Python projects can use `python -m pip install -r requirements.txt`. Go projects can use `go mod download` and `go test ./...`. For public APIs, use `curl -fsSL https://example.com/` in a run step. Network access depends on the worker infrastructure. Workflows cannot enable it themselves. The following restrictions apply in both modes.

Use `runs-on: ubuntu-latest`, shell `run` steps and optionally plain `uses: actions/checkout@v4` for the local checkout. The executor rejects unsupported fields before launching the matching file, including custom containers, services, reusable workflows and strategy matrices. Unapproved actions and a repository-root `.actrc` are rejected. Automatic act loading of `.env`, `.secrets`, `.vars` and `.input` is disabled. Files committed to the checkout can still be read by steps. Keep secrets out of Git.

## Approved JavaScript actions

External actions are disabled by default. On a trusted [bridge worker](../deploy/compose/README.md#job-networking), an administrator can set [JOB_ACTIONS](../deploy/compose/README.md#optional-github-actions) to `actions/*` to allow supported actions from that account. For example:

```yaml
on: push
jobs:
  tools:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with:
          node-version: '22'
      - uses: actions/setup-python@v5
        with:
          python-version: '3.11'
      - uses: actions/setup-go@v5
        with:
          go-version: '1.25.2'
          cache: false
      - run: node -v && python -V && go version
```

The examples use tags for readability. A tag can point to different code on a later run. Check the resolved commit in the log. To pin a version, use the exact same reference in both places:

- Worker setting: `JOB_ACTIONS=actions/setup-node@49933ea5288caeca8642d1e84afbd3f7d6820020`
- Workflow step: `- uses: actions/setup-node@49933ea5288caeca8642d1e84afbd3f7d6820020`

With this single pin the full example above is rejected. Even `actions/setup-node@v4` does not match a SHA rule. Use scalar inputs under `with`. Plain checkout continues to use the verified Backlog commit.

Only public, repository-root JavaScript actions declaring `node20` or `node24` are accepted. act uses the job image's Node runtime. Docker actions, reusable workflows, composite or nested actions, action subdirectories, GitHub tokens and GitHub-hosted caches are outside this feature. Actions that use GitHub APIs, require specific operating systems or assume hosted runner tools can fail. Tool downloads depend on network policy and available builds for the worker architecture.

## Troubleshoot a blocked action

Look for the workflow filename and the action reference in the run log. With an owner rule such as `actions/*`, a SHA must match a current tag exactly. Even a previously successful retry can fail if a tag moved or was deleted.

| Message in the log | What to do |
| --- | --- |
| `no current tag` | Check the repository's tags. Use the full commit SHA of a published tag. If you need the original untagged commit, ask the worker administrator to review that exact `owner/repo@SHA` and add it to `JOB_ACTIONS`. |
| `could not list tags` | Check the repository name and retry. If it persists, ask the administrator to check GitHub connectivity from the worker. The worker could not establish whether the commit is tagged. |
| `is not approved` | Check the owner, repository and exact version against the worker policy. A tag does not match a rule pinned to a SHA. |
| `worker is offline` | Use a shell step with tools available in the image, or request an approved bridge worker. |
| `cannot download` | Confirm the repository is public and the tag or commit exists. Branch names are unsupported. |

## Multiple workflow files

Place trusted push workflows directly in `.backlog/workflows/`. For example:

```text
.backlog/workflows/
├── 01-lint.yml
├── 02-test.yaml
└── 03-build.yml
```

The runner invokes `act push` once per regular `.yml` or `.yaml` file in filename order. It ignores nested files and symlinks. All files share one checkout, a five-minute build deadline and one history entry. With multiple files, job titles include the filename.

A failure marks the whole run as failed. Later files still run while time remains. **Do not rely on filename order to gate a deployment.** Use job dependencies within one workflow for steps that require earlier success. A retry runs all files again.

## Filter workflows by branch

In `serve` and `serve-project`, the branch argument is the default trusted branch. To allow more exact names, set `BACKLOG_EXTRA_BRANCHES` to a comma-separated list without spaces. This applies to every repository served by the process. For example, with `WEBHOOK_TOKEN` set:

```sh
BACKLOG_EXTRA_BRANCHES=develop go run . serve demo@demo.git.backlog.com:/DEMO/app.git main
```

Each workflow can narrow that list. To test both branches, use:

```yaml
on:
  push:
    branches: [main, develop]
```

Use `branches: [main]` in a second file to run it only on main. A plain `on: push` matches every accepted branch. Branch lists support exact names, `*`, `**` and ordered exclusions such as `'!release/private/**'` using Go doublestar matching. Use `branches-ignore` instead of `branches` to exclude a list. This is a subset of GitHub Actions syntax. Path filtering is unsupported.

The receiver ignores unauthorized branches before checkout. After checkout, the runner skips nonmatching files and records a skipped run if none match. Manual runs and retries also evaluate the YAML against their selected branch.

## Pull request workflows

For a trusted same-repository PR from `develop` into `main`, enable pull request creation and update events on the project webhook. Both branches must be explicitly trusted. The example uses [project discovery](BACKLOG.md#discover-a-whole-project). Both receiver modes need `BACKLOG_API_KEY` for PRs. Without it, the fixed receiver ignores PR events.

```sh
BACKLOG_EXTRA_BRANCHES=develop BACKLOG_API_KEY="$(cat ~/.config/backlog-actions/api-key)" go run . serve-project demo.backlog.com DEMO main
```

```yaml
name: PR checks
on:
  pull_request:
    branches: [main]
    types: [opened, edited, synchronize]
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - run: echo "$GITHUB_HEAD_REF -> $GITHUB_BASE_REF"
```

Backlog creation (18) maps to `opened` and update (19) to `edited`. Include `edited` explicitly to run on edits. A plain `on: pull_request` runs on creation and synchronization. Branch filters apply to the destination. There is no merge simulation, comment posting or status reporting.

Keep Git push notifications enabled for synchronization. With an API key, each verified webhook push also queries the [open PR list](https://developer.nulab.com/docs/backlog/api/2/get-pull-request-list/). Each PR whose source matches the pushed branch and whose target is trusted gets a separate `synchronize` attempt after the push run, even if the push workflow fails. A workflow listening to both events can therefore run twice. The worker checks that the PR is still open and the pushed commit is still the branch tip. If the list request fails, the push run still proceeds and the receiver logs the lookup error. Manual runs and retries do not trigger this lookup.

The worker checks the [open PR and its branches](https://developer.nulab.com/docs/backlog/api/2/get-pull-request/) and tests the source branch tip at processing time, including that commit's workflow files. [act](https://nektosact.com/usage/) receives a minimal event with the action, number, head ref and SHA, and base ref. Retries reuse the saved event and commit without checking the current PR state.
