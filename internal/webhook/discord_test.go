package webhook

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWebhookDispatcher_BlocksPrivateAndLoopbackIPs(t *testing.T) {
	disallowed := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.0.5",
		"192.168.1.10",
		"169.254.169.254",
		"0.0.0.0",
		"224.0.0.1",
	}
	for _, raw := range disallowed {
		ip := net.ParseIP(raw)
		if !isDisallowedWebhookIP(ip) {
			t.Errorf("isDisallowedWebhookIP(%s) = false, want true", raw)
		}
	}
	if !isDisallowedWebhookIP(nil) {
		t.Error("isDisallowedWebhookIP(nil) = false, want true")
	}

	allowed := []string{
		"162.159.135.232",
		"2606:4700::6810:85e5",
	}
	for _, raw := range allowed {
		ip := net.ParseIP(raw)
		if isDisallowedWebhookIP(ip) {
			t.Errorf("isDisallowedWebhookIP(%s) = true, want false", raw)
		}
	}

	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	d := NewDispatcher()
	resp, err := d.client.Post(ts.URL, "application/json", strings.NewReader(`{"content":"test"}`))
	if err == nil {
		_ = resp.Body.Close()
		t.Fatalf("expected dispatcher client to block loopback target %s, got HTTP %d", ts.URL, resp.StatusCode)
	}
	if !strings.Contains(err.Error(), "blocked webhook target IP") {
		t.Fatalf("unexpected error from dispatcher client: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 hits on blocked internal test server, got %d", hits.Load())
	}
}
