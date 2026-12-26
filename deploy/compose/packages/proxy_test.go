package main

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestPublicRegistryAddresses(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "10.1.1.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.200", "168.63.129.16", "198.18.1.1", "192.0.2.1", "224.1.1.1", "::1", "::ffff:127.0.0.1", "fd00::1", "fe80::1"} {
		if public(netip.MustParseAddr(addr)) {
			t.Errorf("accepted %s", addr)
		}
	}
	if !public(netip.MustParseAddr("1.1.1.1")) {
		t.Error("rejected public address")
	}
}

func TestDenyUnlistedTunnel(t *testing.T) {
	for _, target := range []string{"registry.npmjs.org:80", "pypi.org.example.com:443", "127.0.0.1:443", "example.com:443", "[::1]:443"} {
		rec := httptest.NewRecorder()
		policy{}.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodConnect, target, nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", target, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	policy{}.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://registry.npmjs.org/", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
}

func TestInternetDenyList(t *testing.T) {
	p, err := parsePolicy("internet", "1.1.1.0/24, 8.8.8.8/32")
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"1.1.1.1", "8.8.8.8", "::ffff:10.0.0.1", "169.254.169.254"} {
		if p.check([]netip.Addr{netip.MustParseAddr("9.9.9.9"), netip.MustParseAddr(ip)}) == nil {
			t.Errorf("accepted mixed response with %s", ip)
		}
	}
	for _, v := range []string{"typo", "10.0.0.0", "::/0"} {
		if _, err := parsePolicy("internet", v); err == nil {
			t.Errorf("accepted %s", v)
		}
	}
	if _, err := parsePolicy("other", ""); err == nil {
		t.Fatal("invalid mode")
	}
	h := p.handler()
	for _, target := range []string{"127.0.0.1:443", "1.1.1.1:443", "9.9.9.9:22", "[::1]:443", "localhost:443"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("CONNECT", target, nil))
		if rec.Code != 403 {
			t.Errorf("%s: %d", target, rec.Code)
		}
	}
	for _, target := range []string{"http://127.0.0.1/", "http://1.1.1.1/", "http://9.9.9.9:8080/", "http://169.254.169.254/"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
		if rec.Code != 403 {
			t.Errorf("%s: %d", target, rec.Code)
		}
	}
}
