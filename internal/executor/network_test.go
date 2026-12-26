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
	// UDP connect asks the kernel for a route without sending a datagram.
	const routes = `const dgram = require("node:dgram")
for (const ip of ["10.0.0.1", "172.16.0.1", "192.168.0.1", "169.254.1.1", "192.0.2.1", "2001:db8::1", "fd00::1"]) {
  const socket = dgram.createSocket(ip.includes(":") ? "udp6" : "udp4")
  socket.connect(9, ip, err => {
    if (!err) throw Error("unexpected route to " + ip)
    socket.close()
    if (!["ENETUNREACH", "EAFNOSUPPORT"].includes(err.code)) throw err
    console.log("no-route", ip)
  })
}`
	const workflow = `name: Network
on: push
jobs:
  probe:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: |
          test "$(ls -A /sys/class/net)" = lo || exit 1
          node routes.js || exit 1
          node probe.js
`
	for name, data := range map[string]string{workflowDir + "/network.yml": workflow, "probe.js": client, "routes.js": routes} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	if err := runWorkflows(ctx, dir, "main", strings.Repeat("a", 40), &logs, nil); err != nil {
		t.Fatalf("%v\n%s", err, logs.String())
	}
	check()
	if strings.Count(logs.String(), "| no-route ") != 7 {
		t.Fatalf("incomplete route checks: %s", logs.String())
	}
	if strings.Contains(logs.String(), "| host-reachable") {
		t.Fatal("job reached the Docker host loopback listener")
	}
	if !strings.Contains(logs.String(), "| host-refused") {
		t.Fatalf("missing connection refusal: %s", logs.String())
	}
}
