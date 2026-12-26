package executor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJobRuntime(t *testing.T) {
	t.Setenv("JOB_NETWORK", "")
	if _, network, err := jobRuntime(); err != nil || network != "none" {
		t.Fatal(network, err)
	}
	t.Setenv("JOB_NETWORK", "host")
	if _, _, err := jobRuntime(); err == nil {
		t.Fatal("accepted arbitrary network")
	}
}

func TestPackageJobs(t *testing.T) {
	if os.Getenv("TEST_PACKAGES") != "1" {
		t.Skip("requires the packages Compose stack and act")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/npm")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JOB_NETWORK", "packages")
	const workflow = `name: Packages
on: push
jobs:
  install:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: |
          set -eu
          python - <<'PYTHON'
          import http.client, socket, errno
          with open("/proc/net/route") as routes:
              assert all(line.split()[1] != "00000000" for line in list(routes)[1:])
          for target in ["example.invalid", "127.0.0.1", "10.0.0.1", "169.254.169.254"]:
              client = http.client.HTTPConnection("registry", 3128, timeout=5)
              client.request("CONNECT", target + ":443", headers={"Host": target + ":443"})
              assert client.getresponse().status == 403
              client.close()
          with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
              assert sock.connect_ex(("192.0.2.1", 443)) == errno.ENETUNREACH
          PYTHON
      - run: npm ci
      - run: npm test
      - run: npm run build
      - run: npm install --no-save is-number@6.0.0
      - run: python -m pip install --disable-pip-version-check idna==3.10
      - run: go mod download rsc.io/quote@v1.5.2
      - run: echo packages-ok
`
	runNetworkJob(t, ctx, dir, workflow, "packages-ok")
}

func TestInternetJobs(t *testing.T) {
	if os.Getenv("TEST_INTERNET") != "1" {
		t.Skip("requires internet proxy stack and act")
	}
	t.Setenv("JOB_NETWORK", "internet")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	const workflow = `name: Internet
on: push
jobs:
  curl:
    runs-on: ubuntu-latest
    steps:
      - run: |
          set -eu
          curl -fsSL --max-time 25 https://example.com/ | grep -q 'Example Domain'
          python - <<'PYTHON'
          import http.client, socket, errno
          for host in ["127.0.0.1", "10.1.1.1", "169.254.169.254", "localhost"]:
              for method, target in [("CONNECT",host+":443"), ("GET","http://"+host+"/")]:
                  c = http.client.HTTPConnection("registry", 3128, timeout=5)
                  c.request(method,target,headers={"Host":host+":443" if method=="CONNECT" else host})
                  assert c.getresponse().status == 403
                  c.close()
          with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
              assert sock.connect_ex(("192.0.2.1",443)) == errno.ENETUNREACH
          PYTHON
          echo internet-ok
`
	runNetworkJob(t, ctx, t.TempDir(), workflow, "internet-ok")
}

func runNetworkJob(t *testing.T, ctx context.Context, dir, workflow, marker string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, workflowDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workflowDir, "packages.yml"), []byte(workflow), 0600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	if err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), &logs, nil); err != nil || !strings.Contains(logs.String(), "| "+marker) {
		t.Fatalf("%v\n%s", err, logs.String())
	}
}
