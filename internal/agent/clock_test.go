package agent

import (
	"net/http"
	"testing"
	"time"
)

func TestCheckServerClockSkew(t *testing.T) {
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	header := base.Format(http.TimeFormat)

	skew, ok := checkServerClockSkew(base.Add(2*time.Second), header)
	if !ok || skew != 2*time.Second {
		t.Fatalf("skew=%s ok=%v, want 2s true", skew, ok)
	}
	skew, ok = checkServerClockSkew(base.Add(-30*time.Second), header)
	if !ok || skew != -30*time.Second {
		t.Fatalf("skew=%s ok=%v, want -30s true", skew, ok)
	}
	if _, ok := checkServerClockSkew(base, ""); ok {
		t.Fatal("expected empty Date header to return ok=false")
	}
}
