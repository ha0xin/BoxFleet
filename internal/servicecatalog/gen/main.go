// Command gen regenerates internal/servicecatalog/data/services.tsv from
// v2fly/domain-list-community, AdguardTeam/HostlistsRegistry (router
// app-control blocked services), and curated high-frequency modern services.
//
// It is run by hand, never at build time and never by the server. See
// README.md in this directory for the regeneration procedure and the pruning
// policy.
package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// serviceSpec binds one upstream v2fly/domain-list-community list to a BoxFleet
// service key, display label, and functional category.
type serviceSpec struct {
	List     string
	Key      string
	Label    string
	Category string
}

type extraServiceSpec struct {
	Stage    string
	Key      string
	Label    string
	Category string
	Suffixes []string
	Exacts   []string
}

func loadCustomServices(path string) (pre, post, fallback []extraServiceSpec, err error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil, nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read custom services %s: %w", path, err)
	}
	for lineNo, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 5 {
			return nil, nil, nil, fmt.Errorf("%s:%d: expected 5 tab-separated columns, got %d", path, lineNo+1, len(parts))
		}
		stage := strings.ToUpper(strings.TrimSpace(parts[0]))
		key := strings.TrimSpace(parts[1])
		label := strings.TrimSpace(parts[2])
		category := strings.TrimSpace(parts[3])
		var suffixes []string
		for _, d := range strings.Split(parts[4], ",") {
			d = strings.ToLower(strings.Trim(strings.TrimSpace(d), "."))
			if d != "" {
				suffixes = append(suffixes, d)
			}
		}
		if key == "" || label == "" || category == "" || len(suffixes) == 0 {
			return nil, nil, nil, fmt.Errorf("%s:%d: incomplete custom service row", path, lineNo+1)
		}
		spec := extraServiceSpec{Stage: stage, Key: key, Label: label, Category: category, Suffixes: suffixes}
		switch stage {
		case "PRE":
			pre = append(pre, spec)
		case "POST":
			post = append(post, spec)
		case "FALLBACK":
			fallback = append(fallback, spec)
		default:
			return nil, nil, nil, fmt.Errorf("%s:%d: unknown stage %q (want PRE, POST, or FALLBACK)", path, lineNo+1, stage)
		}
	}
	return pre, post, fallback, nil
}

// allowlist is the committed pruning policy for v2fly/domain-list-community.
// Order matters: specific services must precede umbrella lists.
var allowlist = []serviceSpec{
	// Google properties, most specific first.
	{List: "youtube", Key: "youtube", Label: "YouTube", Category: "video"},
	{List: "google-deepmind", Key: "google-gemini", Label: "Google Gemini", Category: "ai"},
	{List: "google-play", Key: "google-play", Label: "Google Play", Category: "platform"},
	{List: "google-scholar", Key: "google-scholar", Label: "Google Scholar", Category: "education"},
	{List: "android", Key: "android", Label: "Android", Category: "platform"},
	{List: "blogspot", Key: "blogspot", Label: "Blogger", Category: "social"},
	{List: "firebase", Key: "firebase", Label: "Firebase", Category: "developer"},
	{List: "google", Key: "google", Label: "Google", Category: "search"},

	// Microsoft properties.
	{List: "github", Key: "github", Label: "GitHub", Category: "developer"},
	{List: "microsoft-dev", Key: "microsoft-dev", Label: "Microsoft Dev", Category: "developer"},
	{List: "bing", Key: "bing", Label: "Bing", Category: "search"},
	{List: "onedrive", Key: "onedrive", Label: "OneDrive", Category: "storage"},
	{List: "xbox", Key: "xbox", Label: "Xbox", Category: "gaming"},
	{List: "azure", Key: "azure", Label: "Azure", Category: "cloud"},
	{List: "msn", Key: "msn", Label: "MSN", Category: "news"},
	{List: "microsoft", Key: "microsoft", Label: "Microsoft", Category: "productivity"},

	// Apple properties.
	{List: "icloud", Key: "icloud", Label: "iCloud", Category: "storage"},
	{List: "apple-intelligence", Key: "apple-intelligence", Label: "Apple Intelligence", Category: "ai"},
	{List: "apple-music", Key: "apple-music", Label: "Apple Music", Category: "music"},
	{List: "apple-tvplus", Key: "apple-tv", Label: "Apple TV+", Category: "video"},
	{List: "apple-podcasts", Key: "apple-podcasts", Label: "Apple Podcasts", Category: "music"},
	{List: "itunes", Key: "itunes", Label: "iTunes", Category: "music"},
	{List: "apple-update", Key: "apple-update", Label: "Apple Updates", Category: "platform"},
	{List: "apple", Key: "apple", Label: "Apple", Category: "platform"},

	// Amazon properties.
	{List: "primevideo", Key: "prime-video", Label: "Prime Video", Category: "video"},
	{List: "imdb", Key: "imdb", Label: "IMDb", Category: "reference"},
	{List: "kindle", Key: "kindle", Label: "Kindle", Category: "reference"},
	{List: "aws", Key: "aws", Label: "AWS", Category: "cloud"},
	{List: "amazon", Key: "amazon", Label: "Amazon", Category: "shopping"},

	// Meta properties.
	{List: "instagram", Key: "instagram", Label: "Instagram", Category: "social"},
	{List: "whatsapp", Key: "whatsapp", Label: "WhatsApp", Category: "messaging"},
	{List: "messenger", Key: "messenger", Label: "Messenger", Category: "messaging"},
	{List: "threads", Key: "threads", Label: "Threads", Category: "social"},
	{List: "oculus", Key: "oculus", Label: "Meta Quest", Category: "gaming"},
	{List: "facebook", Key: "facebook", Label: "Facebook", Category: "social"},
	{List: "meta", Key: "meta", Label: "Meta", Category: "social"},

	// Social and community.
	{List: "twitter", Key: "twitter", Label: "X (Twitter)", Category: "social"},
	{List: "tiktok", Key: "tiktok", Label: "TikTok", Category: "social"},
	{List: "douyin", Key: "douyin", Label: "Douyin", Category: "social"},
	{List: "xiaohongshu", Key: "xiaohongshu", Label: "Xiaohongshu", Category: "social"},
	{List: "kuaishou", Key: "kuaishou", Label: "Kuaishou", Category: "social"},
	{List: "reddit", Key: "reddit", Label: "Reddit", Category: "social"},
	{List: "linkedin", Key: "linkedin", Label: "LinkedIn", Category: "social"},
	{List: "pinterest", Key: "pinterest", Label: "Pinterest", Category: "social"},
	{List: "tumblr", Key: "tumblr", Label: "Tumblr", Category: "social"},
	{List: "bluesky", Key: "bluesky", Label: "Bluesky", Category: "social"},
	{List: "quora", Key: "quora", Label: "Quora", Category: "social"},
	{List: "medium", Key: "medium", Label: "Medium", Category: "news"},
	{List: "vk", Key: "vk", Label: "VK", Category: "social"},
	{List: "zhihu", Key: "zhihu", Label: "Zhihu", Category: "social"},
	{List: "douban", Key: "douban", Label: "Douban", Category: "social"},
	{List: "sina", Key: "sina", Label: "Sina Weibo", Category: "social"},
	{List: "imgur", Key: "imgur", Label: "Imgur", Category: "social"},
	{List: "flickr", Key: "flickr", Label: "Flickr", Category: "social"},
	{List: "dribbble", Key: "dribbble", Label: "Dribbble", Category: "social"},
	{List: "deviantart", Key: "deviantart", Label: "DeviantArt", Category: "social"},
	{List: "pixiv", Key: "pixiv", Label: "pixiv", Category: "social"},
	{List: "linuxdo", Key: "linuxdo", Label: "LINUX DO", Category: "social"},
	{List: "nodeseek", Key: "nodeseek", Label: "NodeSeek", Category: "social"},

	// Messaging and meetings.
	{List: "telegram", Key: "telegram", Label: "Telegram", Category: "messaging"},
	{List: "signal", Key: "signal", Label: "Signal", Category: "messaging"},
	{List: "discord", Key: "discord", Label: "Discord", Category: "messaging"},
	{List: "line", Key: "line", Label: "LINE", Category: "messaging"},
	{List: "viber", Key: "viber", Label: "Viber", Category: "messaging"},
	{List: "kakao", Key: "kakao", Label: "KakaoTalk", Category: "messaging"},
	{List: "slack", Key: "slack", Label: "Slack", Category: "productivity"},
	{List: "zoom", Key: "zoom", Label: "Zoom", Category: "productivity"},
	{List: "webex", Key: "webex", Label: "Webex", Category: "productivity"},
	{List: "teamviewer", Key: "teamviewer", Label: "TeamViewer", Category: "productivity"},
	{List: "feishu", Key: "feishu", Label: "Feishu (Lark)", Category: "productivity"},

	// Video and music.
	{List: "netflix", Key: "netflix", Label: "Netflix", Category: "video"},
	{List: "hulu", Key: "hulu", Label: "Hulu", Category: "video"},
	{List: "disney", Key: "disney", Label: "Disney+", Category: "video"},
	{List: "hbo", Key: "hbo", Label: "HBO Max", Category: "video"},
	{List: "twitch", Key: "twitch", Label: "Twitch", Category: "video"},
	{List: "vimeo", Key: "vimeo", Label: "Vimeo", Category: "video"},
	{List: "dailymotion", Key: "dailymotion", Label: "Dailymotion", Category: "video"},
	{List: "bilibili", Key: "bilibili", Label: "Bilibili", Category: "video"},
	{List: "iqiyi", Key: "iqiyi", Label: "iQIYI", Category: "video"},
	{List: "youku", Key: "youku", Label: "Youku", Category: "video"},
	{List: "niconico", Key: "niconico", Label: "Niconico", Category: "video"},
	{List: "plex", Key: "plex", Label: "Plex", Category: "video"},
	{List: "spotify", Key: "spotify", Label: "Spotify", Category: "music"},
	{List: "soundcloud", Key: "soundcloud", Label: "SoundCloud", Category: "music"},

	// Gaming.
	{List: "steam", Key: "steam", Label: "Steam", Category: "gaming"},
	{List: "epicgames", Key: "epic-games", Label: "Epic Games", Category: "gaming"},
	{List: "ea", Key: "ea", Label: "EA", Category: "gaming"},
	{List: "ubisoft", Key: "ubisoft", Label: "Ubisoft", Category: "gaming"},
	{List: "riot", Key: "riot", Label: "Riot Games", Category: "gaming"},
	{List: "blizzard", Key: "blizzard", Label: "Blizzard", Category: "gaming"},
	{List: "mihoyo", Key: "mihoyo", Label: "HoYoverse (miHoYo)", Category: "gaming"},
	{List: "roblox", Key: "roblox", Label: "Roblox", Category: "gaming"},
	{List: "nintendo", Key: "nintendo", Label: "Nintendo", Category: "gaming"},
	{List: "playstation", Key: "playstation", Label: "PlayStation", Category: "gaming"},
	{List: "gog", Key: "gog", Label: "GOG", Category: "gaming"},

	// AI.
	{List: "openai", Key: "openai", Label: "OpenAI", Category: "ai"},
	{List: "anthropic", Key: "anthropic", Label: "Anthropic", Category: "ai"},
	{List: "huggingface", Key: "huggingface", Label: "Hugging Face", Category: "ai"},
	{List: "perplexity", Key: "perplexity", Label: "Perplexity", Category: "ai"},

	// Developer and cloud.
	{List: "gitlab", Key: "gitlab", Label: "GitLab", Category: "developer"},
	{List: "codeberg", Key: "codeberg", Label: "Codeberg", Category: "developer"},
	{List: "sourceforge", Key: "sourceforge", Label: "SourceForge", Category: "developer"},
	{List: "stackexchange", Key: "stackexchange", Label: "Stack Exchange", Category: "developer"},
	{List: "docker", Key: "docker", Label: "Docker", Category: "developer"},
	{List: "jetbrains", Key: "jetbrains", Label: "JetBrains", Category: "developer"},
	{List: "unity", Key: "unity", Label: "Unity", Category: "developer"},
	{List: "anaconda", Key: "anaconda", Label: "Anaconda", Category: "developer"},
	{List: "homebrew", Key: "homebrew", Label: "Homebrew", Category: "developer"},
	{List: "nvidia", Key: "nvidia", Label: "NVIDIA", Category: "platform"},
	{List: "amd", Key: "amd", Label: "AMD", Category: "platform"},
	{List: "intel", Key: "intel", Label: "Intel", Category: "platform"},
	{List: "lenovo", Key: "lenovo", Label: "Lenovo", Category: "platform"},
	{List: "hp", Key: "hp", Label: "HP", Category: "platform"},
	{List: "hpe", Key: "hp", Label: "HP", Category: "platform"},
	{List: "heroku", Key: "heroku", Label: "Heroku", Category: "cloud"},
	{List: "vercel", Key: "vercel", Label: "Vercel", Category: "cloud"},
	{List: "netlify", Key: "netlify", Label: "Netlify", Category: "cloud"},
	{List: "digitalocean", Key: "digitalocean", Label: "DigitalOcean", Category: "cloud"},
	{List: "vultr", Key: "vultr", Label: "Vultr", Category: "cloud"},
	{List: "oracle", Key: "oracle", Label: "Oracle", Category: "cloud"},
	{List: "ibm", Key: "ibm", Label: "IBM", Category: "cloud"},
	{List: "salesforce", Key: "salesforce", Label: "Salesforce", Category: "productivity"},
	{List: "atlassian", Key: "atlassian", Label: "Atlassian", Category: "productivity"},
	{List: "cloudflare", Key: "cloudflare", Label: "Cloudflare", Category: "cdn"},
	{List: "akamai", Key: "akamai", Label: "Akamai", Category: "cdn"},
	{List: "fastly", Key: "fastly", Label: "Fastly", Category: "cdn"},
	{List: "jsdelivr", Key: "jsdelivr", Label: "jsDelivr", Category: "cdn"},

	// Productivity, storage, and mail.
	{List: "notion", Key: "notion", Label: "Notion", Category: "productivity"},
	{List: "figma", Key: "figma", Label: "Figma", Category: "productivity"},
	{List: "canva", Key: "canva", Label: "Canva", Category: "productivity"},
	{List: "adobe", Key: "adobe", Label: "Adobe", Category: "productivity"},
	{List: "autodesk", Key: "autodesk", Label: "Autodesk", Category: "productivity"},
	{List: "zoho", Key: "zoho", Label: "Zoho", Category: "productivity"},
	{List: "wps", Key: "wps", Label: "WPS Office", Category: "productivity"},
	{List: "kingsoft", Key: "kingsoft", Label: "Kingsoft", Category: "platform"},
	{List: "linguee", Key: "deepl", Label: "DeepL", Category: "productivity"},
	{List: "dropbox", Key: "dropbox", Label: "Dropbox", Category: "storage"},
	{List: "mega", Key: "mega", Label: "MEGA", Category: "storage"},
	{List: "protonmail", Key: "proton", Label: "Proton", Category: "email"},
	{List: "tutanota", Key: "tutanota", Label: "Tuta", Category: "email"},

	// Finance, commerce, and travel.
	{List: "paypal", Key: "paypal", Label: "PayPal", Category: "finance"},
	{List: "stripe", Key: "stripe", Label: "Stripe", Category: "finance"},
	{List: "visa", Key: "visa", Label: "Visa", Category: "finance"},
	{List: "mastercard", Key: "mastercard", Label: "Mastercard", Category: "finance"},
	{List: "wise", Key: "wise", Label: "Wise", Category: "finance"},
	{List: "binance", Key: "binance", Label: "Binance", Category: "finance"},
	{List: "kraken", Key: "kraken", Label: "Kraken", Category: "finance"},
	{List: "ebay", Key: "ebay", Label: "eBay", Category: "shopping"},
	{List: "shopify", Key: "shopify", Label: "Shopify", Category: "shopping"},
	{List: "shopee", Key: "shopee", Label: "Shopee", Category: "shopping"},
	{List: "walmart", Key: "walmart", Label: "Walmart", Category: "shopping"},
	{List: "target", Key: "target", Label: "Target", Category: "shopping"},
	{List: "bestbuy", Key: "bestbuy", Label: "Best Buy", Category: "shopping"},
	{List: "jd", Key: "jd", Label: "JD.com", Category: "shopping"},
	{List: "pinduoduo", Key: "pinduoduo", Label: "Pinduoduo", Category: "shopping"},
	{List: "meituan", Key: "meituan", Label: "Meituan", Category: "shopping"},
	{List: "dewu", Key: "dewu", Label: "Dewu", Category: "shopping"},
	// Alibaba sub-products before umbrella alibaba.
	{List: "aliyun-drive", Key: "aliyun-drive", Label: "Alibaba Cloud Drive", Category: "storage"},
	{List: "aliyun", Key: "alibaba-cloud", Label: "Alibaba Cloud", Category: "cloud"},
	{List: "alibabacloud", Key: "alibaba-cloud", Label: "Alibaba Cloud", Category: "cloud"},
	{List: "amap", Key: "amap", Label: "Amap", Category: "travel"},
	{List: "umeng", Key: "ads", Label: "Ads and tracking", Category: "ads"},
	{List: "alibaba", Key: "alibaba", Label: "Alibaba", Category: "shopping"},
	{List: "booking", Key: "booking", Label: "Booking.com", Category: "travel"},
	{List: "ctrip", Key: "ctrip", Label: "Trip.com (Ctrip)", Category: "travel"},
	{List: "didi", Key: "didi", Label: "DiDi", Category: "travel"},
	{List: "airbnb", Key: "airbnb", Label: "Airbnb", Category: "travel"},
	{List: "uber", Key: "uber", Label: "Uber", Category: "travel"},

	// News and reference.
	{List: "nytimes", Key: "nytimes", Label: "The New York Times", Category: "news"},
	{List: "bbc", Key: "bbc", Label: "BBC", Category: "news"},
	{List: "cnn", Key: "cnn", Label: "CNN", Category: "news"},
	{List: "reuters", Key: "reuters", Label: "Reuters", Category: "news"},
	{List: "bloomberg", Key: "bloomberg", Label: "Bloomberg", Category: "news"},
	{List: "wsj", Key: "wsj", Label: "The Wall Street Journal", Category: "news"},
	{List: "economist", Key: "economist", Label: "The Economist", Category: "news"},
	{List: "theguardian", Key: "theguardian", Label: "The Guardian", Category: "news"},
	{List: "duckduckgo", Key: "duckduckgo", Label: "DuckDuckGo", Category: "search"},
	{List: "wikimedia", Key: "wikimedia", Label: "Wikipedia", Category: "reference"},
	{List: "archive", Key: "archive", Label: "Internet Archive", Category: "reference"},
	{List: "zotero", Key: "zotero", Label: "Zotero", Category: "reference"},
	{List: "doi", Key: "doi", Label: "DOI", Category: "reference"},
	{List: "embl", Key: "embl", Label: "EMBL-EBI", Category: "reference"},

	// Education.
	{List: "coursera", Key: "coursera", Label: "Coursera", Category: "education"},
	{List: "udemy", Key: "udemy", Label: "Udemy", Category: "education"},
	{List: "edx", Key: "edx", Label: "edX", Category: "education"},
	{List: "khanacademy", Key: "khanacademy", Label: "Khan Academy", Category: "education"},
	{List: "duolingo", Key: "duolingo", Label: "Duolingo", Category: "education"},
	{List: "skillshare", Key: "skillshare", Label: "Skillshare", Category: "education"},

	// Security and networking tools.
	{List: "tailscale", Key: "tailscale", Label: "Tailscale", Category: "security"},
	{List: "bitwarden", Key: "bitwarden", Label: "Bitwarden", Category: "security"},
	{List: "lastpass", Key: "lastpass", Label: "LastPass", Category: "security"},
	{List: "letsencrypt", Key: "letsencrypt", Label: "Let's Encrypt", Category: "security"},
	{List: "digicert", Key: "digicert", Label: "DigiCert", Category: "security"},
	{List: "eset", Key: "eset", Label: "ESET", Category: "security"},
	{List: "hcaptcha", Key: "hcaptcha", Label: "hCaptcha", Category: "security"},
	{List: "speedtest", Key: "speedtest", Label: "Speedtest", Category: "diagnostics"},
	{List: "sb", Key: "ipsb", Label: "IP.SB", Category: "diagnostics"},

	// Tencent sub-products before umbrella tencent.
	{List: "qcloud", Key: "tencent-cloud", Label: "Tencent Cloud", Category: "cloud"},
	{List: "tencent-tme", Key: "qq-music", Label: "QQ Music (TME)", Category: "music"},
	{List: "tencent-games", Key: "tencent-games", Label: "Tencent Games", Category: "gaming"},
	{List: "sogou", Key: "sogou", Label: "Sogou", Category: "search"},

	// Umbrella Chinese platforms; keep after specific services.
	{List: "baidu", Key: "baidu", Label: "Baidu", Category: "search"},
	{List: "netease", Key: "netease", Label: "NetEase", Category: "platform"},
	{List: "bytedance", Key: "bytedance", Label: "ByteDance", Category: "platform"},
	{List: "tencent", Key: "tencent", Label: "Tencent", Category: "platform"},
}

// fallbackAllowlist contains low-priority functional v2fly category-* buckets
// evaluated AFTER all named vendor services (v2fly, extra, and AdGuard) so
// long-tail domains still receive meaningful functional categories without
// stealing traffic from specific brands.
var fallbackAllowlist = []serviceSpec{
	{List: "category-cas", Key: "certificate-authorities", Label: "Certificate Authorities", Category: "security"},
	{List: "category-ai-!cn", Key: "ai-services", Label: "Other AI Services", Category: "ai"},
	{List: "category-ai-cn", Key: "ai-services", Label: "Other AI Services", Category: "ai"},
	{List: "category-scholar-!cn", Key: "academic-research", Label: "Academic & Research", Category: "reference"},
	{List: "category-education-cn", Key: "education", Label: "Universities & Education", Category: "education"},
	{List: "category-ip-geo-detect", Key: "ip-lookup", Label: "IP & Geo Lookup", Category: "diagnostics"},
	{List: "category-ntp", Key: "ntp", Label: "Time Sync (NTP)", Category: "diagnostics"},
	{List: "category-collaborate-cn", Key: "remote-desktop", Label: "Remote Desktop & Collab", Category: "productivity"},
	{List: "category-dev", Key: "developer-tools", Label: "Other Dev Tools", Category: "developer"},
	{List: "category-ads-all", Key: "ads", Label: "Ads and tracking", Category: "ads"},
	{List: "category-porn", Key: "adult", Label: "Adult", Category: "adult"},
}

// adguardAlias maps AdGuard HostlistsRegistry service IDs onto existing
// BoxFleet canonical service keys so their domain rules enrich the same
// service instead of creating duplicate entries.
var adguardAlias = map[string]string{
	"amazon_streaming":       "prime-video",
	"apple_streaming":        "apple-tv",
	"activision_blizzard":    "blizzard",
	"battle_net":             "blizzard",
	"blizzard_entertainment": "blizzard",
	"chatgpt":                "openai",
	"claude":                 "anthropic",
	"disneyplus":             "disney",
	"electronic_arts":        "ea",
	"epic_games":             "epic-games",
	"gemini":                 "google-gemini",
	"grok":                   "xai",
	"hbomax":                 "hbo",
	"kakaotalk":              "kakao",
	"origin":                 "ea",
	"playstore":              "google-play",
	"qq":                     "tencent-video",
	"riot_games":             "riot",
	"spotify_video":          "spotify",
	"weibo":                  "sina",
	"xboxlive":               "xbox",
}

// adguardCategoryOverride fixes AdGuard group tags that are too coarse or
// misleading in BoxFleet's taxonomy (e.g. music apps under "streaming").
var adguardCategoryOverride = map[string]string{
	"deezer":      "music",
	"tidal":       "music",
	"iheartradio": "music",
	"coolapk":     "social",
	"kook":        "messaging",
	"privacy":     "finance",
}

var adguardLabelOverride = map[string]string{
	"privacy": "Privacy.com",
}

// adguardCategory maps AdGuard HostlistsRegistry groups onto BoxFleet categories.
var adguardCategory = map[string]string{
	"ai":             "ai",
	"cdn":            "cdn",
	"dating":         "dating",
	"gambling":       "gambling",
	"gaming":         "gaming",
	"hosting":        "storage",
	"messenger":      "messaging",
	"privacy":        "security",
	"shopping":       "shopping",
	"social_network": "social",
	"software":       "platform",
	"streaming":      "video",
}

const (
	defaultRepo       = "v2fly/domain-list-community"
	defaultRef        = "master"
	defaultAdGuardURL = "https://raw.githubusercontent.com/AdguardTeam/HostlistsRegistry/main/assets/services.json"
)

type adguardRegistry struct {
	BlockedServices []adguardService `json:"blocked_services"`
}

type adguardService struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Group string   `json:"group"`
	Rules []string `json:"rules"`
}

func main() {
	var (
		src        = flag.String("src", "", "path to an extracted domain-list-community `data` directory; when empty the upstream tarball is downloaded")
		repo       = flag.String("repo", defaultRepo, "GitHub repository to download when -src is empty")
		ref        = flag.String("ref", defaultRef, "git ref to download when -src is empty")
		adguardURL = flag.String("adguard", defaultAdGuardURL, "URL or local path to AdguardTeam/HostlistsRegistry assets/services.json (empty disables)")
		customPath = flag.String("custom", "internal/servicecatalog/gen/custom.tsv", "path to declarative custom service patches TSV (empty disables)")
		out        = flag.String("out", "internal/servicecatalog/data/services.tsv", "output TSV path")
		version    = flag.String("version", "", "dataset version stamp; defaults to today's UTC date")
	)
	flag.Parse()

	if *version == "" {
		*version = time.Now().UTC().Format("2006-01-02")
	}

	preCustom, postCustom, fallbackCustom, err := loadCustomServices(*customPath)
	if err != nil {
		fail(err)
	}
	lists, origin, err := loadLists(*src, *repo, *ref)
	if err != nil {
		fail(err)
	}
	var adguard []adguardService
	if strings.TrimSpace(*adguardURL) != "" {
		adguard, err = loadAdGuard(*adguardURL)
		if err != nil {
			fail(err)
		}
		origin += " + AdguardTeam/HostlistsRegistry"
	}

	catalog, err := build(lists, adguard, preCustom, postCustom, fallbackCustom)
	if err != nil {
		fail(err)
	}
	if err := write(*out, *version, origin, catalog); err != nil {
		fail(err)
	}

	rules := 0
	for _, svc := range catalog {
		rules += len(svc.Suffixes) + len(svc.Exacts)
	}
	fmt.Fprintf(os.Stderr, "wrote %s: %d services, %d rules, source %s\n", *out, len(catalog), rules, origin)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "servicecatalog/gen:", err)
	os.Exit(1)
}

type service struct {
	serviceSpec
	Suffixes []string
	Exacts   []string
}

func loadAdGuard(source string) ([]adguardService, error) {
	var raw []byte
	var err error
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		resp, err := http.Get(source) //nolint:gosec // operator-supplied URL, run by hand
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("download %s: unexpected status %s", source, resp.Status)
		}
		raw, err = io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
	} else {
		raw, err = os.ReadFile(source)
		if err != nil {
			return nil, err
		}
	}
	var reg adguardRegistry
	if err := json.Unmarshal(raw, &reg); err != nil {
		return nil, fmt.Errorf("parse AdGuard services.json: %w", err)
	}
	return reg.BlockedServices, nil
}

func parseAdGuardRule(raw string) (rule, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "!") || strings.HasPrefix(s, "@@") {
		return rule{}, false
	}
	// Strip AdGuard modifiers ($important, $dnstype=..., etc.) and trailing ^.
	if idx := strings.IndexByte(s, '$'); idx >= 0 {
		s = s[:idx]
	}
	kind := ruleSuffix
	switch {
	case strings.HasPrefix(s, "||"):
		s = strings.TrimPrefix(s, "||")
		kind = ruleSuffix
	case strings.HasPrefix(s, "|"):
		s = strings.TrimPrefix(s, "|")
		kind = ruleExact
	default:
		return rule{}, false
	}
	s = strings.TrimSuffix(s, "^")
	if strings.ContainsAny(s, "/*|?^") {
		return rule{}, false
	}
	s = strings.ToLower(strings.Trim(s, "."))
	if !validDomain(s) {
		return rule{}, false
	}
	return rule{kind: kind, value: s}, true
}

func loadLists(src, repo, ref string) (map[string][]string, string, error) {
	if src != "" {
		lists, err := loadListsFromDir(src)
		if err != nil {
			return nil, "", err
		}
		return lists, fmt.Sprintf("%s (local: %s)", defaultRepo, filepath.Clean(src)), nil
	}
	return loadListsFromTarball(repo, ref)
}

func loadListsFromDir(dir string) (map[string][]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	lists := make(map[string][]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		lists[entry.Name()] = strings.Split(string(raw), "\n")
	}
	if len(lists) == 0 {
		return nil, fmt.Errorf("no list files found under %s", dir)
	}
	return lists, nil
}

func loadListsFromTarball(repo, ref string) (map[string][]string, string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/tarball/%s", repo, ref)
	resp, err := http.Get(url) //nolint:gosec // operator-supplied repository, run by hand
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("download %s: unexpected status %s", url, resp.Status)
	}

	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, "", err
	}
	defer gz.Close()

	lists := make(map[string][]string, 2048)
	root := ""
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, "", err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		clean := path.Clean(header.Name)
		parts := strings.Split(clean, "/")
		if len(parts) != 3 || parts[1] != "data" {
			continue
		}
		root = parts[0]
		raw, err := io.ReadAll(tr)
		if err != nil {
			return nil, "", err
		}
		lists[parts[2]] = strings.Split(string(raw), "\n")
	}
	if len(lists) == 0 {
		return nil, "", fmt.Errorf("download %s: archive contained no data/ entries", url)
	}
	return lists, fmt.Sprintf("%s@%s (%s)", repo, ref, root), nil
}

func build(lists map[string][]string, adguard []adguardService, preExtra, postExtra, fallbackExtra []extraServiceSpec) ([]service, error) {
	suffixOwner := map[string]string{}
	exactOwner := map[string]string{}
	collected := make([]service, 0, len(allowlist)+len(preExtra)+len(postExtra)+len(fallbackExtra)+len(adguard))
	indexByKey := map[string]int{}

	ensureService := func(spec serviceSpec) *service {
		if idx, ok := indexByKey[spec.Key]; ok {
			return &collected[idx]
		}
		indexByKey[spec.Key] = len(collected)
		collected = append(collected, service{serviceSpec: spec})
		return &collected[len(collected)-1]
	}

	claim := func(svc *service, suffixes, exacts []string) {
		for _, domain := range suffixes {
			if _, taken := suffixOwner[domain]; taken {
				continue
			}
			// Never allow a later umbrella list (e.g. tencent's
			// badjs.weixinbridge.com) to claim a subdomain beneath a domain
			// already owned by an earlier, more specific service (e.g. wechat).
			if owner := nearestOwner(domain, suffixOwner); owner != "" && owner != svc.Key {
				continue
			}
			suffixOwner[domain] = svc.Key
			svc.Suffixes = append(svc.Suffixes, domain)
		}
		for _, domain := range exacts {
			if _, taken := exactOwner[domain]; taken {
				continue
			}
			// Never allow a later umbrella list's exact rule (e.g. tencent's
			// full:badjs.weixinbridge.com) to override an earlier, more
			// specific service's suffix ownership (e.g. wechat's weixinbridge.com).
			if owner := nearestOwner(domain, suffixOwner); owner != "" && owner != svc.Key {
				continue
			}
			exactOwner[domain] = svc.Key
			svc.Exacts = append(svc.Exacts, domain)
		}
	}

	// 1. Declarative PRE sub-products before umbrella lists.
	for _, extra := range preExtra {
		svc := ensureService(serviceSpec{List: "custom:" + extra.Key, Key: extra.Key, Label: extra.Label, Category: extra.Category})
		claim(svc, extra.Suffixes, extra.Exacts)
	}

	// 2. Curated v2fly/domain-list-community allowlist.
	for _, spec := range allowlist {
		suffixes, exacts, err := expand(lists, spec.List)
		if err != nil {
			return nil, err
		}
		svc := ensureService(spec)
		claim(svc, suffixes, exacts)
	}

	// 3. Declarative POST independent services & enrichments.
	for _, extra := range postExtra {
		svc := ensureService(serviceSpec{List: "custom:" + extra.Key, Key: extra.Key, Label: extra.Label, Category: extra.Category})
		claim(svc, extra.Suffixes, extra.Exacts)
	}

	// 4. AdGuard HostlistsRegistry blocked services (enrich existing keys and add
	// router app-control services not in v2fly).
	for _, ag := range adguard {
		key := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(ag.ID)), "_", "-")
		if mapped, ok := adguardAlias[ag.ID]; ok {
			key = mapped
		}
		if key == "" {
			continue
		}
		cat := adguardCategory[ag.Group]
		if override, ok := adguardCategoryOverride[key]; ok {
			cat = override
		}
		if cat == "" {
			cat = "platform"
		}
		label := strings.TrimSpace(ag.Name)
		if override, ok := adguardLabelOverride[key]; ok {
			label = override
		}
		var suffixes, exacts []string
		for _, raw := range ag.Rules {
			r, ok := parseAdGuardRule(raw)
			if !ok {
				continue
			}
			if r.kind == ruleExact {
				exacts = append(exacts, r.value)
			} else {
				suffixes = append(suffixes, r.value)
			}
		}
		if len(suffixes)+len(exacts) == 0 {
			continue
		}
		svc := ensureService(serviceSpec{
			List:     "adguard:" + ag.ID,
			Key:      key,
			Label:    label,
			Category: cat,
		})
		claim(svc, suffixes, exacts)
	}

	// 5. Low-priority v2fly category-* fallback buckets for long-tail traffic.
	for _, spec := range fallbackAllowlist {
		suffixes, exacts, err := expand(lists, spec.List)
		if err != nil {
			return nil, err
		}
		svc := ensureService(spec)
		claim(svc, suffixes, exacts)
	}

	// 6. Lowest-priority institutional suffix fallbacks (.edu, .gov, etc.).
	for _, extra := range fallbackExtra {
		svc := ensureService(serviceSpec{List: "custom:" + extra.Key, Key: extra.Key, Label: extra.Label, Category: extra.Category})
		claim(svc, extra.Suffixes, extra.Exacts)
	}

	// Prune redundant rules and drop any AdGuard-only services that contributed
	// zero net rules after earlier sources claimed all their domains.
	out := make([]service, 0, len(collected))
	var emptyRequired []string
	for i := range collected {
		svc := &collected[i]
		svc.Suffixes = pruneSuffixes(svc.Key, svc.Suffixes, suffixOwner)
		svc.Exacts = pruneExacts(svc.Key, svc.Exacts, suffixOwner)
		sort.Strings(svc.Suffixes)
		sort.Strings(svc.Exacts)
		if len(svc.Suffixes)+len(svc.Exacts) == 0 {
			if !strings.HasPrefix(svc.List, "adguard:") {
				emptyRequired = append(emptyRequired, fmt.Sprintf("%s (list %s)", svc.Key, svc.List))
			}
			continue
		}
		out = append(out, *svc)
	}
	if len(emptyRequired) > 0 {
		return nil, fmt.Errorf("services contributed no rules: %s", strings.Join(emptyRequired, ", "))
	}
	return out, nil
}

func expand(lists map[string][]string, name string) (suffixes, exacts []string, err error) {
	visited := map[string]bool{}
	var walk func(string) error
	walk = func(list string) error {
		if visited[list] {
			return nil
		}
		visited[list] = true
		lines, ok := lists[list]
		if !ok {
			return fmt.Errorf("upstream list %q not found", list)
		}
		for _, line := range lines {
			rule, ok := parseRule(line)
			if !ok {
				continue
			}
			switch rule.kind {
			case ruleInclude:
				if err := walk(rule.value); err != nil {
					return err
				}
			case ruleSuffix:
				suffixes = append(suffixes, rule.value)
			case ruleExact:
				exacts = append(exacts, rule.value)
			}
		}
		return nil
	}
	if err := walk(name); err != nil {
		return nil, nil, err
	}
	return suffixes, exacts, nil
}

type ruleKind int

const (
	ruleSkip ruleKind = iota
	ruleInclude
	ruleSuffix
	ruleExact
)

type rule struct {
	kind  ruleKind
	value string
}

func parseRule(line string) (rule, bool) {
	if idx := strings.IndexByte(line, '#'); idx >= 0 {
		line = line[:idx]
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return rule{}, false
	}
	value := strings.Fields(line)[0]

	kind := ruleSuffix
	if idx := strings.IndexByte(value, ':'); idx >= 0 {
		prefix, rest := value[:idx], value[idx+1:]
		switch prefix {
		case "include":
			return rule{kind: ruleInclude, value: rest}, rest != ""
		case "full":
			kind, value = ruleExact, rest
		case "domain":
			value = rest
		default:
			return rule{kind: ruleSkip}, false
		}
	}

	value = strings.ToLower(strings.Trim(value, "."))
	if !validDomain(value) {
		return rule{kind: ruleSkip}, false
	}
	return rule{kind: kind, value: value}, true
}

// brandTLDs are single-label private corporate TLDs (dot-brand gTLDs) that
// legitimately identify a single vendor (e.g. cloud.microsoft, turns.goog,
// safebrowsing.apple). Generic registry TLDs (.app, .dev, .zip, .cn) are
// deliberately excluded so unrelated websites are never misattributed.
var brandTLDs = map[string]bool{
	"alibaba":   true,
	"alipay":    true,
	"android":   true,
	"apple":     true,
	"aws":       true,
	"azure":     true,
	"baidu":     true,
	"bing":      true,
	"chrome":    true,
	"cisco":     true,
	"garmin":    true,
	"gmail":     true,
	"goog":      true,
	"google":    true,
	"ibm":       true,
	"intel":     true,
	"lenovo":    true,
	"microsoft": true,
	"netflix":   true,
	"nokia":     true,
	"nvidia":    true,
	"oracle":    true,
	"samsung":   true,
	"sony":      true,
	"taobao":    true,
	"tmall":     true,
	"weibo":     true,
	"xbox":      true,
	"youtube":   true,
}

func validDomain(domain string) bool {
	if domain == "" {
		return false
	}
	if !strings.Contains(domain, ".") {
		return brandTLDs[domain]
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" {
			return false
		}
		for _, r := range label {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			default:
				return false
			}
		}
	}
	return true
}

func pruneSuffixes(key string, domains []string, owner map[string]string) []string {
	kept := domains[:0]
	for _, domain := range domains {
		if nearestOwner(parent(domain), owner) == key {
			continue
		}
		kept = append(kept, domain)
	}
	return kept
}

func pruneExacts(key string, domains []string, owner map[string]string) []string {
	kept := domains[:0]
	for _, domain := range domains {
		if nearestOwner(domain, owner) == key {
			continue
		}
		kept = append(kept, domain)
	}
	return kept
}

func nearestOwner(domain string, owner map[string]string) string {
	for domain != "" {
		if key, ok := owner[domain]; ok {
			return key
		}
		domain = parent(domain)
	}
	return ""
}

func parent(domain string) string {
	if idx := strings.IndexByte(domain, '.'); idx >= 0 {
		return domain[idx+1:]
	}
	return ""
}

func write(out, version, origin string, catalog []service) error {
	rules := 0
	for _, svc := range catalog {
		rules += len(svc.Suffixes) + len(svc.Exacts)
	}

	var b strings.Builder
	b.WriteString("# BoxFleet service catalog. Generated by internal/servicecatalog/gen — do not edit by hand.\n")
	b.WriteString("# Upstream data is MIT/GPL-3.0-compatible metadata; see gen/README.md for the regeneration procedure.\n")
	b.WriteString("# S<TAB>key<TAB>label<TAB>category starts a service block; D suffix rules and F exact\n")
	b.WriteString("# rules that follow belong to it.\n")
	fmt.Fprintf(&b, "!version\t%s\n", version)
	fmt.Fprintf(&b, "!source\t%s\n", origin)
	fmt.Fprintf(&b, "!services\t%d\n", len(catalog))
	fmt.Fprintf(&b, "!rules\t%d\n", rules)
	for _, svc := range catalog {
		fmt.Fprintf(&b, "S\t%s\t%s\t%s\n", svc.Key, svc.Label, svc.Category)
		for _, domain := range svc.Suffixes {
			fmt.Fprintf(&b, "D\t%s\n", domain)
		}
		for _, domain := range svc.Exacts {
			fmt.Fprintf(&b, "F\t%s\n", domain)
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, []byte(b.String()), 0o644)
}
