package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakePNGBytes(seed byte) []byte {
	buf := make([]byte, 160)
	copy(buf, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	for i := 8; i < len(buf); i++ {
		buf[i] = seed
	}
	return buf
}

func TestValidatePublicDomainRejectsUnsafeHosts(t *testing.T) {
	for _, bad := range []string{"", "127.0.0.1", "::1", "localhost", "foo.invalid", "nas.local", "a/b.com", "singapore2"} {
		if _, ok := validatePublicDomain(bad); ok {
			t.Fatalf("validatePublicDomain(%q) unexpectedly succeeded", bad)
		}
	}
	got, ok := validatePublicDomain("CathayPacific.COM.")
	if !ok || got != "cathaypacific.com" {
		t.Fatalf("validatePublicDomain = (%q, %v), want (cathaypacific.com, true)", got, ok)
	}
}

func TestFaviconCacheFetchesPersistsAndRejectsDefaultGlobe(t *testing.T) {
	dir := t.TempDir()
	defaultGlobe := fakePNGBytes(0xaa)
	cathayIcon := fakePNGBytes(0xbb)

	var upstreamCalls atomic.Int32
	cache := newFaviconCache(dir)
	cache.client = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			upstreamCalls.Add(1)
			rawURL := r.URL.String()
			var body []byte
			status := http.StatusOK
			switch {
			case strings.Contains(rawURL, "boxfleet-probe.invalid"):
				body = defaultGlobe
			case strings.Contains(rawURL, "cathaypacific.com") && strings.Contains(rawURL, "google.com"):
				body = cathayIcon
			case strings.Contains(rawURL, "missing.example.org") && strings.Contains(rawURL, "google.com"):
				body = defaultGlobe
			default:
				status = http.StatusNotFound
			}
			return &http.Response{
				StatusCode: status,
				Body:       io.NopCloser(bytes.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	icons := cache.fetchBatch(context.Background(), []string{"cathaypacific.com", "missing.example.org", "127.0.0.1"})
	if !strings.HasPrefix(icons["cathaypacific.com"], "data:image/png;base64,") {
		t.Fatalf("expected PNG data URI for cathaypacific.com, got %q", icons["cathaypacific.com"])
	}
	if _, exists := icons["missing.example.org"]; exists {
		t.Fatalf("default globe should have been rejected for missing.example.org")
	}

	// Second call must hit memory cache without issuing any new upstream request.
	before := upstreamCalls.Load()
	icons2 := cache.fetchBatch(context.Background(), []string{"cathaypacific.com", "missing.example.org"})
	if icons2["cathaypacific.com"] != icons["cathaypacific.com"] {
		t.Fatalf("cached icon mismatch")
	}
	if upstreamCalls.Load() != before {
		t.Fatalf("expected 0 upstream calls on cached lookup, got %d", upstreamCalls.Load()-before)
	}

	// A fresh cache instance pointed at the same directory must hit disk cache.
	restarted := newFaviconCache(dir)
	restarted.client = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			t.Fatalf("unexpected upstream call after restart: %s", r.URL.String())
			return nil, nil
		}),
	}
	icons3 := restarted.fetchBatch(context.Background(), []string{"cathaypacific.com", "missing.example.org"})
	if icons3["cathaypacific.com"] != icons["cathaypacific.com"] {
		t.Fatalf("disk-cached icon mismatch after restart")
	}
}
