// Command proxy forwards TLS tunnels only to public package registries.
// Run this on a dedicated Docker host with no access to private infrastructure.
package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"time"
)

var registries = map[string]bool{
	"registry.npmjs.org:443":     true,
	"registry.yarnpkg.com:443":   true,
	"pypi.org:443":               true,
	"files.pythonhosted.org:443": true,
	"proxy.golang.org:443":       true,
	"sum.golang.org:443":         true,
}

// Use IPv4 only. Reject non-public ranges including shared address space,
// link-local metadata addresses, protocol assignments and benchmarking ranges.
var special = []netip.Prefix{
	netip.MustParsePrefix("168.63.129.16/32"),
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func public(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range special {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func connect(ctx context.Context, target string) net.Conn {
	host, port, _ := net.SplitHostPort(target)
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !public(ip) {
			continue
		}
		// Pin the checked address instead of resolving a second time.
		conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn
		}
	}
	return nil
}

func tunnel(w http.ResponseWriter, r *http.Request) {
	if r.Method != "CONNECT" || !registries[r.RequestURI] || r.Host != r.RequestURI {
		http.Error(w, "registry denied", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	upstream := connect(ctx, r.RequestURI)
	if upstream == nil {
		http.Error(w, "registry unavailable", http.StatusBadGateway)
		return
	}
	defer upstream.Close()
	client, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	deadline := time.Now().Add(10 * time.Minute)
	client.SetDeadline(deadline)
	upstream.SetDeadline(deadline)
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	go func() { io.Copy(upstream, rw.Reader); upstream.Close() }()
	io.Copy(client, upstream)
}

func main() {
	server := http.Server{Addr: ":3128", Handler: http.HandlerFunc(tunnel), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	log.Fatal(server.ListenAndServe())
}
