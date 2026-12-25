// Package servicecatalog maps a network-event target host onto a
// product-level service.
//
// Classification is a pure function over an embedded snapshot of
// v2fly/domain-list-community plus operator-supplied overrides — the same
// geosite ecosystem sing-box and Mihomo consume. The package never touches the
// database and never reaches the network: callers load overrides themselves
// and hand them in via WithOverrides.
//
// Classification happens at read time, not at ingest time, so a dataset bump
// retroactively improves historical views with no backfill.
package servicecatalog

import (
	"cmp"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/publicsuffix"

	"github.com/haoxin/boxfleet/internal/servicecatalog/data"
)

// Source records which rule produced a Classification.
const (
	SourceOverride     = "override"
	SourceCatalog      = "catalog"
	SourcePublicSuffix = "publicsuffix"
	SourceIP           = "ip"
	SourceInvalid      = "invalid"
	SourceUnknown      = "unknown"
)

// Category values assigned by the fallback chain rather than by the dataset.
const (
	CategoryDirectIP     = "direct-ip"
	CategoryInvalidHost  = "invalid"
	CategoryUnclassified = "unclassified"
	CategoryUnknown      = "unknown"
	CategoryCustom       = "custom"
)

// ServiceUnknown, ServiceDirectIP, and ServiceInvalidHost are synthetic service
// keys used when a host is missing, an unclassified IP literal, or a non-ICANN
// / local / synthetic hostname.
const (
	ServiceUnknown     = "unknown"
	ServiceDirectIP    = "direct-ip"
	ServiceInvalidHost = "invalid-host"
)

// Classification is the result of resolving one host.
type Classification struct {
	Service  string
	Label    string
	Category string
	Source   string
}

// ServiceInfo describes a known service in the catalog for UI selectors.
type ServiceInfo struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Category string `json:"category"`
}

// Services returns every distinct service defined in the catalog (plus built-in
// public DNS resolvers, Direct IP, and any active overrides), sorted by label.
func (c *Catalog) Services() []ServiceInfo {
	byKey := make(map[string]ServiceInfo, 512)
	add := func(e entry) {
		if e.service == "" {
			return
		}
		if _, exists := byKey[e.service]; !exists {
			byKey[e.service] = ServiceInfo{Key: e.service, Label: e.label, Category: e.category}
		}
	}
	for _, e := range c.overrides {
		add(e)
	}
	for _, e := range c.suffixes {
		add(e)
	}
	for _, e := range c.exacts {
		add(e)
	}
	for _, e := range wellKnownPublicDNS {
		add(e)
	}
	byKey[ServiceDirectIP] = ServiceInfo{Key: ServiceDirectIP, Label: "Direct IP", Category: CategoryDirectIP}
	byKey[ServiceInvalidHost] = ServiceInfo{Key: ServiceInvalidHost, Label: "Invalid / Local", Category: CategoryInvalidHost}
	out := make([]ServiceInfo, 0, len(byKey))
	for _, info := range byKey {
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b ServiceInfo) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)),
			cmp.Compare(a.Key, b.Key),
		)
	})
	return out
}

// Categories returns every distinct category present in the catalog, sorted
// alphabetically, including synthetic fallback buckets.
func (c *Catalog) Categories() []string {
	seen := make(map[string]struct{}, 32)
	for _, info := range c.Services() {
		if info.Category != "" {
			seen[info.Category] = struct{}{}
		}
	}
	seen[CategoryUnclassified] = struct{}{}
	out := make([]string, 0, len(seen))
	for cat := range seen {
		out = append(out, cat)
	}
	slices.Sort(out)
	return out
}

// Override is an operator-supplied rule that takes precedence over the
// embedded dataset. Suffix matches the host itself and any subdomain of it.
type Override struct {
	Suffix   string
	Service  string
	Label    string
	Category string
}

type entry struct {
	service  string
	label    string
	category string
}

// Catalog resolves hosts to services. A Catalog is immutable and safe for
// concurrent use; WithOverrides derives a new one rather than mutating.
type Catalog struct {
	version   string
	source    string
	suffixes  map[string]entry
	exacts    map[string]entry
	overrides map[string]entry
}

var (
	defaultOnce    sync.Once
	defaultCatalog *Catalog
)

// Default returns the embedded catalog. The dataset is generated and
// committed, so a parse failure is a build-time defect rather than a runtime
// condition and is reported as a panic.
func Default() *Catalog {
	defaultOnce.Do(func() {
		parsed, err := parse(data.ServicesTSV)
		if err != nil {
			panic("servicecatalog: embedded dataset is invalid: " + err.Error())
		}
		defaultCatalog = parsed
	})
	return defaultCatalog
}

// Version is the embedded dataset stamp, e.g. "2026-07-26". Overrides do not
// change it.
func Version() string { return Default().version }

// Source describes where the embedded dataset came from.
func Source() string { return Default().source }

// WithOverrides returns a catalog that consults overrides ahead of the
// embedded dataset. The receiver is left untouched.
//
// Overrides with an empty suffix or an empty service are ignored. An empty
// label defaults to the service key and an empty category to CategoryCustom,
// so every classification carries a displayable label and a groupable
// category.
func (c *Catalog) WithOverrides(overrides []Override) *Catalog {
	if len(overrides) == 0 {
		return c
	}
	normalized := make(map[string]entry, len(overrides))
	for _, o := range overrides {
		suffix := normalizeHost(o.Suffix)
		service := strings.TrimSpace(o.Service)
		if suffix == "" || service == "" {
			continue
		}
		label := strings.TrimSpace(o.Label)
		if label == "" {
			label = service
		}
		category := strings.TrimSpace(o.Category)
		if category == "" {
			category = CategoryCustom
		}
		normalized[suffix] = entry{service: service, label: label, category: category}
	}
	if len(normalized) == 0 {
		return c
	}
	derived := *c
	derived.overrides = normalized
	return &derived
}

var wellKnownPublicDNS = map[string]entry{
	"8.8.8.8":               {service: "google-dns", label: "Google DNS", category: "dns"},
	"8.8.4.4":               {service: "google-dns", label: "Google DNS", category: "dns"},
	"2001:4860:4860::8888":  {service: "google-dns", label: "Google DNS", category: "dns"},
	"2001:4860:4860::8844":  {service: "google-dns", label: "Google DNS", category: "dns"},
	"1.1.1.1":               {service: "cloudflare-dns", label: "Cloudflare DNS", category: "dns"},
	"1.0.0.1":               {service: "cloudflare-dns", label: "Cloudflare DNS", category: "dns"},
	"2606:4700:4700::1111":  {service: "cloudflare-dns", label: "Cloudflare DNS", category: "dns"},
	"2606:4700:4700::1001":  {service: "cloudflare-dns", label: "Cloudflare DNS", category: "dns"},
	"9.9.9.9":               {service: "quad9-dns", label: "Quad9 DNS", category: "dns"},
	"149.112.112.112":       {service: "quad9-dns", label: "Quad9 DNS", category: "dns"},
	"2620:fe::fe":           {service: "quad9-dns", label: "Quad9 DNS", category: "dns"},
	"2620:fe::9":            {service: "quad9-dns", label: "Quad9 DNS", category: "dns"},
	"223.5.5.5":             {service: "alidns", label: "AliDNS", category: "dns"},
	"223.6.6.6":             {service: "alidns", label: "AliDNS", category: "dns"},
	"2400:3200::1":          {service: "alidns", label: "AliDNS", category: "dns"},
	"2400:3200:baba::1":     {service: "alidns", label: "AliDNS", category: "dns"},
	"119.29.29.29":          {service: "dnspod", label: "DNSPod", category: "dns"},
	"119.28.28.28":          {service: "dnspod", label: "DNSPod", category: "dns"},
	"94.140.14.14":          {service: "adguard-dns", label: "AdGuard DNS", category: "dns"},
	"94.140.15.15":          {service: "adguard-dns", label: "AdGuard DNS", category: "dns"},
	"2a10:50c0::ad1:ff":     {service: "adguard-dns", label: "AdGuard DNS", category: "dns"},
	"2a10:50c0::ad2:ff":     {service: "adguard-dns", label: "AdGuard DNS", category: "dns"},
}

// Classify resolves host, which may carry any casing and an optional trailing
// dot or IPv6 brackets. The fallback chain is: empty, IP literal (with known
// public DNS resolvers), override, embedded catalog, eTLD+1, raw host.
func (c *Catalog) Classify(host string) Classification {
	name := normalizeHost(host)
	if name == "" {
		return Classification{
			Service:  ServiceUnknown,
			Label:    "Unknown",
			Category: CategoryUnknown,
			Source:   SourceUnknown,
		}
	}
	if ip := net.ParseIP(name); ip != nil {
		canonical := ip.String()
		if found, ok := wellKnownPublicDNS[canonical]; ok {
			return classification(found, SourceCatalog)
		}
		return Classification{
			Service:  ServiceDirectIP,
			Label:    "Direct IP",
			Category: CategoryDirectIP,
			Source:   SourceIP,
		}
	}
	if found, ok := lookupSuffix(c.overrides, name); ok {
		return classification(found, SourceOverride)
	}
	if found, ok := c.exacts[name]; ok {
		return classification(found, SourceCatalog)
	}
	if found, ok := lookupSuffix(c.suffixes, name); ok {
		return classification(found, SourceCatalog)
	}
	if isInvalidOrLocalHost(name) {
		return Classification{
			Service:  ServiceInvalidHost,
			Label:    "Invalid / Local",
			Category: CategoryInvalidHost,
			Source:   SourceInvalid,
		}
	}
	if etld1, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil && etld1 != "" {
		return Classification{
			Service:  etld1,
			Label:    etld1,
			Category: CategoryUnclassified,
			Source:   SourcePublicSuffix,
		}
	}
	return Classification{
		Service:  name,
		Label:    name,
		Category: CategoryUnclassified,
		Source:   SourceUnknown,
	}
}

func classification(e entry, source string) Classification {
	return Classification{Service: e.service, Label: e.label, Category: e.category, Source: source}
}

// lookupSuffix walks name right-to-left on label boundaries, so the longest
// matching suffix wins and "notyoutube.com" never matches "youtube.com".
func lookupSuffix(rules map[string]entry, name string) (entry, bool) {
	if len(rules) == 0 {
		return entry{}, false
	}
	for candidate := name; candidate != ""; {
		if found, ok := rules[candidate]; ok {
			return found, true
		}
		idx := strings.IndexByte(candidate, '.')
		if idx < 0 {
			break
		}
		candidate = candidate[idx+1:]
	}
	return entry{}, false
}

// isInvalidOrLocalHost reports whether a non-IP hostname lacks a real ICANN
// top-level domain (e.g. single-label names like "singapore2", RFC 2606/6761
// reserved TLDs like ".invalid" / ".local" / ".internal", or synthetic probes
// like "res.res.res.res" and "x.x.x"). Private PSL entries such as "github.io"
// or "googleapis.com" still have an ICANN top-level label ("io", "com") and
// return false.
func isInvalidOrLocalHost(name string) bool {
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 || dot == len(name)-1 {
		return true
	}
	tld := name[dot+1:]
	_, icann := publicsuffix.PublicSuffix("x." + tld)
	return !icann
}

// normalizeHost lowercases, removes IPv6 brackets and optional ":port" suffixes,
// and drops leading and trailing dots, so both "Example.COM." and the
// ".example.com" spelling operators tend to type into an override resolve to
// the same key. log_events.target_host is stored with its original casing, so
// every lookup must normalize.
func normalizeHost(host string) string {
	name := strings.TrimSpace(host)
	if len(name) > 1 && name[0] == '[' && name[len(name)-1] == ']' {
		name = name[1 : len(name)-1]
	}
	if net.ParseIP(name) == nil {
		if splitHost, _, err := net.SplitHostPort(name); err == nil && splitHost != "" {
			name = splitHost
		}
	}
	name = strings.Trim(name, ".")
	return strings.ToLower(name)
}

// parse reads the generated TSV. `S` starts a service block; the `D` (suffix)
// and `F` (exact) rules that follow belong to it.
func parse(text string) (*Catalog, error) {
	c := &Catalog{
		suffixes: make(map[string]entry, 32768),
		exacts:   make(map[string]entry, 1024),
	}
	var current entry
	haveService := false

	for lineNo, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "!") {
			key, value, _ := strings.Cut(strings.TrimPrefix(line, "!"), "\t")
			switch key {
			case "version":
				c.version = value
			case "source":
				c.source = value
			}
			continue
		}
		kind, rest, ok := strings.Cut(line, "\t")
		if !ok {
			return nil, fmt.Errorf("line %d: missing tab separator", lineNo+1)
		}
		switch kind {
		case "S":
			fields := strings.Split(rest, "\t")
			if len(fields) != 3 || fields[0] == "" {
				return nil, fmt.Errorf("line %d: malformed service record", lineNo+1)
			}
			current = entry{service: fields[0], label: fields[1], category: fields[2]}
			haveService = true
		case "D", "F":
			if !haveService {
				return nil, fmt.Errorf("line %d: rule before any service record", lineNo+1)
			}
			if rest == "" {
				return nil, fmt.Errorf("line %d: empty domain", lineNo+1)
			}
			if kind == "D" {
				c.suffixes[rest] = current
			} else {
				c.exacts[rest] = current
			}
		default:
			return nil, fmt.Errorf("line %d: unknown record kind %q", lineNo+1, kind)
		}
	}
	if c.version == "" {
		return nil, fmt.Errorf("dataset is missing a !version header")
	}
	if len(c.suffixes)+len(c.exacts) == 0 {
		return nil, fmt.Errorf("dataset contains no rules")
	}
	return c, nil
}
