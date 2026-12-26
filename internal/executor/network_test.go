package executor

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestJobNetwork characterizes the local Docker backend. Set REQUIRE_JOB_ISOLATION=1
// to reject a reachable host loopback service on a candidate worker.
func TestJobNetwork(t *testing.T) {
	if os.Getenv("TEST_ACT") != "1" {
		t.Skip("requires act and Docker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).Output()
		if err != nil {
			t.Fatalf("docker %s: %v", args[0], err)
		}
		return strings.TrimSpace(string(out))
	}
	const image = "node:26.15.1-trixie-slim"
	// Bind only to Docker host loopback, on a kernel-assigned port.
	marker := rand.Text()
	server := fmt.Sprintf(`const s=require("http").createServer((_,r)=>r.end("%s"));
 s.listen(0,"127.0.0.1",()=>console.log(s.address().port))`, marker)
	id := docker("run", "--rm", "-d", "--network=host", image, "node", "-e", server)
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if err := exec.CommandContext(cleanup, "docker", "rm", "-f", id).Run(); err != nil {
			t.Errorf("remove listener %s: %v", id, err)
		}
	}()
	var port string
	for i := 0; i < 50; i++ {
		if port = docker("logs", id); port != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		t.Fatal("listener did not report a valid port")
	}
	client := fmt.Sprintf(`fetch("http://127.0.0.1:%s/",{redirect:"error",signal:AbortSignal.timeout(3000)})
 .then(r=>r.text()).then(body=>{
   if(body!=="%s") throw Error("unexpected response")
   console.log("host-reachable")
 },err=>{
   if(err.cause?.code!=="ECONNREFUSED") throw err
   console.log("host-refused")
 })`, port, marker)
	check := func() {
		t.Helper()
		if docker("run", "--rm", "--network=host", image, "node", "-e", client) != "host-reachable" {
			t.Fatal("listener control failed")
		}
	}
	check()
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := os.MkdirAll(filepath.Join(dir, workflowDir), 0700); err != nil {
		t.Fatal(err)
	}
	const workflow = `name: Network
on: push
jobs:
  probe:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: node probe.js
`
	for name, data := range map[string]string{workflowDir + "/network.yml": workflow, "probe.js": client} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, network := range []string{"default", "bridge"} {
		t.Run(network, func(t *testing.T) {
			if network == "bridge" {
				if err := os.WriteFile(filepath.Join(home, ".actrc"), []byte("--network bridge\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var logs bytes.Buffer
			if err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), &logs, nil); err != nil {
				t.Fatalf("%v\n%s", err, logs.String())
			}
			check()
			switch {
			case strings.Contains(logs.String(), "| host-reachable"):
				t.Log("Job reached the Docker host loopback listener")
				if network == "bridge" || os.Getenv("REQUIRE_JOB_ISOLATION") == "1" {
					t.Fatal("host loopback must be isolated")
				}
			case strings.Contains(logs.String(), "| host-refused"):
				t.Log("Job connection to the Docker host loopback listener was refused")
			default:
				t.Fatal("missing probe result")
			}
		})
	}
}
