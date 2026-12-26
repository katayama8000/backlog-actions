// Command proxy filters outbound job traffic.
// Run this on a dedicated Docker host with no access to private infrastructure.
package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"os"
	"strings"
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

var denied = errors.New("destination denied")

type policy struct {
	internet bool
	blocked  []netip.Prefix
}

func parsePolicy(mode, extra string) (policy, error) {
	p := policy{internet: mode == "internet"}
	if mode != "packages" && !p.internet {
		return policy{}, errors.New("invalid proxy mode")
	}
	if extra != "" {
		for _, item := range strings.Split(extra, ",") {
			prefix, err := netip.ParsePrefix(strings.TrimSpace(item))
			if err != nil || !prefix.Addr().Is4() {
				return policy{}, errors.New("expected IPv4 CIDRs in JOB_DENY_CIDRS")
			}
			p.blocked = append(p.blocked, prefix)
		}
	}
	return p, nil
}

func (p policy) check(ips []netip.Addr) error {
	if len(ips) == 0 {
		return denied
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !public(ip) {
			return denied
		}
		for _, prefix := range p.blocked {
			if prefix.Contains(ip) {
				return denied
			}
		}
	}
	return nil
}

// Validate all DNS answers and dial only a checked numeric IP. Clients must
// request another tunnel for a redirect to a different destination.
func (p policy) dial(ctx context.Context, network, target string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" || strings.Contains(host, ":") || (port != "443" && port != "80") {
		return nil, denied
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil, err
	}
	if err = p.check(ips); err != nil {
		return nil, err
	}
	for _, ip := range ips {
		conn, dialErr := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort(ip.Unmap().String(), port))
		if dialErr == nil {
			return conn, nil
		}
		err = dialErr
	}
	return nil, err
}

func proxyError(w http.ResponseWriter, _ *http.Request, err error) {
	if errors.Is(err, denied) {
		http.Error(w, "destination denied", http.StatusForbidden)
		return
	}
	http.Error(w, "upstream unavailable", http.StatusBadGateway)
}

func (p policy) handler() http.Handler {
	forward := &httputil.ReverseProxy{
		Rewrite:      func(pr *httputil.ProxyRequest) { pr.Out.Header.Del("Proxy-Authorization") },
		Transport:    &http.Transport{DialContext: p.dial, DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second},
		ErrorHandler: proxyError,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			if r.Host != r.RequestURI || !strings.HasSuffix(r.Host, ":443") || (!p.internet && !registries[r.Host]) {
				proxyError(w, r, denied)
				return
			}
			p.tunnel(w, r)
			return
		}
		if !p.internet || r.URL.Scheme != "http" || r.URL.Hostname() == "" || r.URL.User != nil ||
			(r.URL.Port() != "" && r.URL.Port() != "80") || r.Header.Get("Upgrade") != "" {
			proxyError(w, r, denied)
			return
		}
		forward.ServeHTTP(w, r)
	})
}

func (p policy) tunnel(w http.ResponseWriter, r *http.Request) {
	upstream, err := p.dial(r.Context(), "tcp", r.RequestURI)
	if err != nil {
		proxyError(w, r, err)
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
	p, err := parsePolicy(os.Getenv("PROXY_MODE"), os.Getenv("JOB_DENY_CIDRS"))
	if err != nil {
		log.Fatal(err)
	}
	server := http.Server{Addr: ":3128", Handler: p.handler(), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	log.Fatal(server.ListenAndServe())
}
