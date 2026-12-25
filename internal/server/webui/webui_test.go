package webui

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestHashedAssetsAreCompressedAndCached(t *testing.T) {
	handler := Handler("/admin")
	index := httptest.NewRecorder()
	handler.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/admin/", nil))
	if index.Code != http.StatusOK {
		t.Fatalf("index status = %d", index.Code)
	}
	start := strings.Index(index.Body.String(), `src="`)
	if start < 0 {
		t.Fatal("index has no script")
	}
	start += len(`src="`)
	end := strings.Index(index.Body.String()[start:], `"`)
	if end < 0 {
		t.Fatal("script src is not terminated")
	}
	scriptPath := index.Body.String()[start : start+end]
	if strings.HasPrefix(scriptPath, "./") {
		scriptPath = "/admin/" + strings.TrimPrefix(scriptPath, "./")
	}

	req := httptest.NewRequest(http.MethodGet, scriptPath, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	result := rec.Result()
	defer result.Body.Close()
	if result.StatusCode != http.StatusOK {
		t.Fatalf("asset status = %d", result.StatusCode)
	}
	if got := result.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q", got)
	}
	if got := result.Header.Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Fatalf("Cache-Control = %q", got)
	}
	compressed, err := io.ReadAll(result.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(compressed) >= 500_000 {
		t.Fatalf("compressed script = %d bytes, want < 500000", len(compressed))
	}
}

func TestIndexIsNotStoredAsImmutable(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler("/admin").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/nodes", nil))
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control = %q", got)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "strict-origin-when-cross-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"X-Frame-Options":              "DENY",
		"Cross-Origin-Opener-Policy":   "same-origin-allow-popups",
		"Permissions-Policy":           "camera=(), geolocation=(), microphone=()",
		"Content-Security-Policy":      "frame-ancestors 'none'; object-src 'none'; base-uri 'none'",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestMountRootRedirectsToTrailingSlash(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler("/secret/admin").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/secret/admin?tab=nodes", nil))
	if rec.Code != http.StatusPermanentRedirect {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusPermanentRedirect)
	}
	if got := rec.Header().Get("Location"); got != "/secret/admin/?tab=nodes" {
		t.Fatalf("Location = %q", got)
	}
}

func TestNestedRouteLoadsInitialAssetFromHiddenMount(t *testing.T) {
	handler := Handler("/secret/admin")
	for _, route := range []string{"/secret/admin/mihomo-profiles", "/secret/admin/nodes/node-123", "/secret/admin/network-events/?view=active"} {
		index := httptest.NewRecorder()
		handler.ServeHTTP(index, httptest.NewRequest(http.MethodGet, route, nil))
		if index.Code != http.StatusOK {
			t.Fatalf("%s: index status = %d", route, index.Code)
		}
		start := strings.Index(index.Body.String(), `src="`)
		if start < 0 {
			t.Fatalf("%s: index has no script", route)
		}
		start += len(`src="`)
		end := strings.Index(index.Body.String()[start:], `"`)
		if end < 0 {
			t.Fatalf("%s: script src is not terminated", route)
		}
		scriptPath := index.Body.String()[start : start+end]
		if !strings.HasPrefix(scriptPath, "/secret/admin/assets/") {
			t.Fatalf("%s: script src = %q, want mount-scoped absolute asset", route, scriptPath)
		}

		asset := httptest.NewRecorder()
		handler.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, scriptPath, nil))
		if asset.Code != http.StatusOK {
			t.Fatalf("%s: asset %s status = %d", route, scriptPath, asset.Code)
		}
		if got := asset.Header().Get("Content-Type"); !strings.Contains(got, "javascript") {
			t.Fatalf("%s: Content-Type = %q", route, got)
		}
	}
}

func TestBuiltJavaScriptUsesMountRelativeAssets(t *testing.T) {
	err := fs.WalkDir(assets, "assets/generated/assets", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) != ".js" {
			return nil
		}
		body, err := fs.ReadFile(assets, path)
		if err != nil {
			return err
		}
		if bytes.Contains(body, []byte(`"/admin/`)) {
			t.Errorf("%s contains an absolute /admin asset URL", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
