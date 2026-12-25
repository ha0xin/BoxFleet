package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

const (
	faviconMaxBatchHosts   = 50
	faviconMaxConcurrency  = 8
	faviconMaxMemoryItems  = 2000
	faviconMinBytes        = 100
	faviconMaxBytes        = 16 * 1024
	faviconPositiveTTL     = 30 * 24 * time.Hour
	faviconNegativeTTL     = 24 * time.Hour
	faviconUpstreamTimeout = 4 * time.Second
)

type cachedFavicon struct {
	DataURI   string    `json:"data_uri,omitempty"`
	FetchedAt time.Time `json:"fetched_at"`
}

type faviconCache struct {
	dir    string
	client *http.Client

	mu       sync.RWMutex
	mem      map[string]cachedFavicon
	inflight map[string]*faviconCall

	probeOnce      sync.Once
	rejectedHashes map[string]struct{}
}

type faviconCall struct {
	done chan struct{}
	val  cachedFavicon
}

func newFaviconCache(dir string) *faviconCache {
	if dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	return &faviconCache{
		dir: dir,
		client: &http.Client{
			Timeout: faviconUpstreamTimeout,
		},
		mem:            make(map[string]cachedFavicon, 128),
		inflight:       make(map[string]*faviconCall),
		rejectedHashes: make(map[string]struct{}),
	}
}

func validatePublicDomain(raw string) (string, bool) {
	host := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "."))
	if host == "" || len(host) > 253 {
		return "", false
	}
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return "", false
	}
	dot := strings.LastIndexByte(host, '.')
	if dot <= 0 || dot == len(host)-1 {
		return "", false
	}
	for i := 0; i < len(host); i++ {
		ch := host[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-') {
			return "", false
		}
	}
	tld := host[dot+1:]
	if _, icann := publicsuffix.PublicSuffix("x." + tld); !icann {
		return "", false
	}
	return host, true
}

func (c *faviconCache) isFresh(entry cachedFavicon, now time.Time) bool {
	if entry.FetchedAt.IsZero() {
		return false
	}
	ttl := faviconNegativeTTL
	if entry.DataURI != "" {
		ttl = faviconPositiveTTL
	}
	return now.Sub(entry.FetchedAt) < ttl
}

func (c *faviconCache) diskPath(host string) string {
	if c.dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(host))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:12])+".json")
}

func (c *faviconCache) readDisk(host string, now time.Time) (cachedFavicon, bool) {
	p := c.diskPath(host)
	if p == "" {
		return cachedFavicon{}, false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return cachedFavicon{}, false
	}
	var entry cachedFavicon
	if err := json.Unmarshal(raw, &entry); err != nil {
		return cachedFavicon{}, false
	}
	if !c.isFresh(entry, now) {
		return cachedFavicon{}, false
	}
	return entry, true
}

func (c *faviconCache) writeDisk(host string, entry cachedFavicon) {
	p := c.diskPath(host)
	if p == "" {
		return
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, p)
}

func (c *faviconCache) storeMem(host string, entry cachedFavicon) {
	c.mu.Lock()
	if len(c.mem) >= faviconMaxMemoryItems {
		// Evict a small slice of entries when hitting the memory ceiling.
		evicted := 0
		for k := range c.mem {
			delete(c.mem, k)
			evicted++
			if evicted >= 200 {
				break
			}
		}
	}
	c.mem[host] = entry
	c.mu.Unlock()
}

func (c *faviconCache) initRejectedHashes(ctx context.Context) {
	c.probeOnce.Do(func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			"https://www.google.com/s2/favicons?domain=definitely-does-not-exist-boxfleet-probe.invalid&sz=64", nil)
		if err != nil {
			return
		}
		resp, err := c.client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, faviconMaxBytes+1))
		if err != nil || len(body) == 0 {
			return
		}
		sum := sha256.Sum256(body)
		c.mu.Lock()
		c.rejectedHashes[hex.EncodeToString(sum[:])] = struct{}{}
		c.mu.Unlock()
	})
}

func detectFaviconMime(buf []byte) string {
	if len(buf) < 4 {
		return ""
	}
	if buf[0] == 0x89 && buf[1] == 0x50 && buf[2] == 0x4e && buf[3] == 0x47 {
		return "image/png"
	}
	if buf[0] == 0xff && buf[1] == 0xd8 && buf[2] == 0xff {
		return "image/jpeg"
	}
	if buf[0] == 0x00 && buf[1] == 0x00 && buf[2] == 0x01 && buf[3] == 0x00 {
		return "image/x-icon"
	}
	if len(buf) >= 12 && string(buf[0:4]) == "RIFF" && string(buf[8:12]) == "WEBP" {
		return "image/webp"
	}
	return ""
}

func (c *faviconCache) fetchURL(ctx context.Context, rawURL string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ""
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	buf, err := io.ReadAll(io.LimitReader(resp.Body, faviconMaxBytes+1))
	if err != nil || len(buf) < faviconMinBytes || len(buf) > faviconMaxBytes {
		return ""
	}
	mime := detectFaviconMime(buf)
	if mime == "" {
		return ""
	}
	sum := sha256.Sum256(buf)
	hash := hex.EncodeToString(sum[:])
	c.mu.RLock()
	_, rejected := c.rejectedHashes[hash]
	c.mu.RUnlock()
	if rejected {
		return ""
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(buf)
}

func (c *faviconCache) lookup(ctx context.Context, host string) cachedFavicon {
	now := time.Now().UTC()
	c.mu.RLock()
	if entry, ok := c.mem[host]; ok && c.isFresh(entry, now) {
		c.mu.RUnlock()
		return entry
	}
	c.mu.RUnlock()

	if entry, ok := c.readDisk(host, now); ok {
		c.storeMem(host, entry)
		return entry
	}

	// Deduplicate concurrent upstream fetches for the same host.
	c.mu.Lock()
	if call, ok := c.inflight[host]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.val
		case <-ctx.Done():
			return cachedFavicon{}
		}
	}
	call := &faviconCall{done: make(chan struct{})}
	c.inflight[host] = call
	c.mu.Unlock()

	defer func() {
		close(call.done)
		c.mu.Lock()
		delete(c.inflight, host)
		c.mu.Unlock()
	}()

	c.initRejectedHashes(ctx)

	candidates := []string{
		"https://www.google.com/s2/favicons?domain=" + url.QueryEscape(host) + "&sz=64",
		"https://icons.duckduckgo.com/ip3/" + url.PathEscape(host) + ".ico",
	}
	var uri string
	for _, u := range candidates {
		if got := c.fetchURL(ctx, u); got != "" {
			uri = got
			break
		}
	}
	entry := cachedFavicon{DataURI: uri, FetchedAt: time.Now().UTC()}
	call.val = entry
	c.storeMem(host, entry)
	c.writeDisk(host, entry)
	return entry
}

func (c *faviconCache) fetchBatch(ctx context.Context, rawHosts []string) map[string]string {
	seen := make(map[string]struct{}, min(len(rawHosts), faviconMaxBatchHosts))
	hosts := make([]string, 0, min(len(rawHosts), faviconMaxBatchHosts))
	for _, raw := range rawHosts {
		host, ok := validatePublicDomain(raw)
		if !ok {
			continue
		}
		if _, dup := seen[host]; dup {
			continue
		}
		seen[host] = struct{}{}
		hosts = append(hosts, host)
		if len(hosts) >= faviconMaxBatchHosts {
			break
		}
	}
	icons := make(map[string]string, len(hosts))
	if len(hosts) == 0 {
		return icons
	}

	var mu sync.Mutex
	sem := make(chan struct{}, faviconMaxConcurrency)
	var wg sync.WaitGroup
	for _, host := range hosts {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			entry := c.lookup(ctx, h)
			if entry.DataURI != "" {
				mu.Lock()
				icons[h] = entry.DataURI
				mu.Unlock()
			}
		}(host)
	}
	wg.Wait()
	return icons
}

func adminNetworkEventFaviconsHandler(cache *faviconCache) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(r.URL.Query().Get("hosts"))
		if raw == "" {
			writeJSON(w, map[string]any{"icons": map[string]string{}})
			return
		}
		parts := strings.Split(raw, ",")
		icons := cache.fetchBatch(r.Context(), parts)
		writeJSON(w, map[string]any{"icons": icons})
	}
}
