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
		tunnel(rec, httptest.NewRequest(http.MethodConnect, target, nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", target, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	tunnel(rec, httptest.NewRequest(http.MethodGet, "http://registry.npmjs.org/", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
}
