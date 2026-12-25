#!/usr/bin/env node
/**
 * Offline generator for web/src/components/service-icons.generated.ts.
 *
 * Reads every service key from internal/servicecatalog/data/services.tsv and
 * fetches crisp colorful brand SVGs from:
 *   1. lobehub/lobe-icons (colorful AI/LLM brand icons)
 *   2. homarr-labs/dashboard-icons (colorful dashboard/app brand SVGs)
 *   3. simple-icons CDN (official brand-colored fallback SVGs)
 *
 * All icons are embedded locally as compact data:image/svg+xml URIs so the
 * admin UI makes zero third-party icon requests at runtime.
 */
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "../..");
const tsvPath = path.join(repoRoot, "internal/servicecatalog/data/services.tsv");
const outPath = path.join(repoRoot, "web/src/components/service-icons.generated.ts");

const LOBE_BASE = "https://raw.githubusercontent.com/lobehub/lobe-icons/master/packages/static-svg/icons";
const DASHBOARD_BASE = "https://raw.githubusercontent.com/homarr-labs/dashboard-icons/main/svg";
const SIMPLE_BASE = "https://cdn.simpleicons.org";

// Priority colorful AI/LLM slugs in lobehub/lobe-icons.
const LOBE_SLUGS = {
  openai: ["openai"],
  anthropic: ["claude-color", "anthropic"],
  "google-gemini": ["gemini-color"],
  "google-antigravity": ["antigravity-color", "google-color"],
  deepseek: ["deepseek-color"],
  xai: ["grok", "xai"],
  huggingface: ["huggingface-color"],
  perplexity: ["perplexity-color"],
  mistral: ["mistral-color"],
  qwen: ["qwen-color"],
  kimi: ["kimi-color", "moonshot"],
  monica: ["monica-color"],
  cursor: ["cursor"],
  windsurf: ["windsurf"],
  copilot: ["githubcopilot"],
  dola: ["doubao-color"],
  baidu: ["baidu-color"],
  bytedance: ["bytedance-color"],
  alibaba: ["alibaba-color"],
  "alibaba-cloud": ["alibabacloud-color", "alibaba-color"],
  tencent: ["tencent-color"],
  "tencent-cloud": ["tencentcloud-color", "tencent-color"],
  nvidia: ["nvidia-color"],
  cloudflare: ["cloudflare-color"],
  "cloudflare-dns": ["cloudflare-color"],
  google: ["google-color"],
  gcp: ["googlecloud-color", "google-color"],
  "google-dns": ["google-color"],
  microsoft: ["microsoft-color"],
  "microsoft-dev": ["microsoft-color"],
  aws: ["aws-color"],
  azure: ["azure-color"],
  meta: ["meta-color"],
  github: ["github"]
};

// Explicit slug overrides for homarr-labs/dashboard-icons.
const DASHBOARD_ALIASES = {
  "google-play": ["google-play"],
  "google-scholar": ["google-scholar", "google"],
  "google-calendar": ["google-calendar"],
  "google-drive": ["google-drive"],
  "google-chrome": ["google-chrome", "chrome"],
  gmail: ["gmail"],
  gcp: ["google-cloud"],
  "google-dns": ["google"],
  "cloudflare-dns": ["cloudflare"],
  "adguard-dns": ["adguard-home", "adguard"],
  alidns: ["alibaba-cloud", "alibaba"],
  "alibaba-cloud": ["alibaba-cloud"],
  "aliyun-drive": ["aliyun-drive", "alibaba-cloud"],
  taobao: ["taobao"],
  alipay: ["alipay"],
  amap: ["amap", "gaode"],
  quark: ["quark"],
  "tencent-cloud": ["tencent-cloud"],
  "qq-music": ["qq-music"],
  sogou: ["sogou"],
  vscode: ["visual-studio-code", "vscode"],
  outlook: ["microsoft-outlook", "outlook"],
  "microsoft-edge": ["microsoft-edge", "edge"],
  windows: ["microsoft-windows", "windows"],
  "apple-update": ["apple"],
  "apple-intelligence": ["apple-intelligence", "apple"],
  "apple-music": ["apple-music"],
  "apple-tv": ["apple-tv", "apple-tv-plus"],
  "apple-podcasts": ["apple-podcasts", "apple"],
  "icloud-private-relay": ["icloud"],
  "prime-video": ["amazon-prime-video", "prime-video"],
  twitter: ["x", "twitter"],
  sina: ["sina-weibo", "weibo"],
  disney: ["disney-plus", "disneyplus"],
  hbo: ["max", "hbo-max", "hbo"],
  "epic-games": ["epic-games"],
  riot: ["riot-games"],
  "league-of-legends": ["league-of-legends", "riot-games"],
  "rockstar-games": ["rockstar-games"],
  mihoyo: ["hoyoverse"],
  feishu: ["lark", "feishu"],
  proton: ["proton-mail", "proton"],
  tutanota: ["tuta", "tutanota"],
  wikimedia: ["wikipedia"],
  nytimes: ["new-york-times"],
  wsj: ["wall-street-journal"],
  khanacademy: ["khan-academy"],
  bestbuy: ["best-buy"],
  booking: ["booking-com"],
  stackexchange: ["stack-overflow", "stack-exchange"],
  digitalocean: ["digital-ocean", "digitalocean"],
  codeberg: ["codeberg"],
  "1password": ["1password"],
  "peacock-tv": ["peacock"],
  paramountplus: ["paramount-plus"],
  discoveryplus: ["discovery-plus"],
  kakao: ["kakaotalk"],
  wechat: ["wechat"],
  qq: ["qq", "tencent-qq"],
  douyin: ["tiktok"],
  xiaohongshu: ["xiaohongshu"],
  pinduoduo: ["pinduoduo"],
  meituan: ["meituan"],
  kuaishou: ["kuaishou"],
  jd: ["jd"],
  onedrive: ["microsoft-onedrive", "onedrive"],
  "netease-music": ["netease-cloud-music"],
  oculus: ["meta"],
  playstation: ["playstation"],
  xbox: ["xbox"],
  nintendo: ["nintendo-switch", "nintendo"],
  messenger: ["facebook-messenger", "messenger"],
  blogger: ["blogger"],
  blogspot: ["blogger"],
  "quad9-dns": ["quad9"],
  wps: ["wps-office", "wps"],
  deepl: ["deepl"],
  zotero: ["zotero"],
  lenovo: ["lenovo"],
  amd: ["amd"],
  intel: ["intel"],
  anaconda: ["anaconda"],
  homebrew: ["homebrew"],
  letsencrypt: ["lets-encrypt", "letsencrypt"],
  digicert: ["digicert"],
  eset: ["eset"],
  garmin: ["garmin"],
  arxiv: ["arxiv"],
  warp: ["warp"],
  launchdarkly: ["launchdarkly"],
  ctrip: ["trip", "trip-com"],
  didi: ["didi"],
  pdf24: ["pdf24"],
  "immersive-translate": ["immersive-translate"],
  duckduckgo: ["duckduckgo"],
  hcaptcha: ["hcaptcha"],
  theguardian: ["the-guardian"],
  hp: ["hp"],
  posthog: ["posthog"],
  axiom: ["axiom"],
  arc: ["arc", "arc-browser"],
  brave: ["brave"],
  typora: ["typora"],
  mathworks: ["matlab"],
  surge: ["surge"],
  cleanshot: ["cleanshot-x", "cleanshot"],
  keka: ["keka"],
  bartender: ["bartender"],
  bettertouchtool: ["bettertouchtool"],
  "super-productivity": ["super-productivity"]
};

// Explicit slugs for simple-icons CDN fallback (official brand colors).
const SIMPLE_ALIASES = {
  twitter: "x",
  sina: "sinaweibo",
  "google-play": "googleplay",
  "google-scholar": "googlescholar",
  "google-gemini": "googlegemini",
  "google-calendar": "googlecalendar",
  "google-drive": "googledrive",
  "google-chrome": "googlechrome",
  gmail: "gmail",
  gcp: "googlecloud",
  "google-dns": "google",
  "cloudflare-dns": "cloudflare",
  "adguard-dns": "adguard",
  "quad9-dns": "quad9",
  alidns: "alibabacloud",
  "alibaba-cloud": "alibabacloud",
  taobao: "taobao",
  alipay: "alipay",
  "tencent-cloud": "tencentqq",
  sogou: "sogou",
  vscode: "visualstudiocode",
  outlook: "microsoftoutlook",
  "microsoft-edge": "microsoftedge",
  windows: "windows",
  "apple-music": "applemusic",
  "apple-tv": "appletv",
  "apple-podcasts": "applepodcasts",
  "prime-video": "primevideo",
  "epic-games": "epicgames",
  riot: "riotgames",
  blizzard: "battledotnet",
  "league-of-legends": "leagueoflegends",
  "rockstar-games": "rockstargames",
  disney: "disneyplus",
  hbo: "hbo",
  ea: "ea",
  feishu: "lark",
  proton: "proton",
  tutanota: "tuta",
  wikimedia: "wikipedia",
  nytimes: "newyorktimes",
  khanacademy: "khanacademy",
  bestbuy: "bestbuy",
  booking: "bookingdotcom",
  stackexchange: "stackexchange",
  kakao: "kakaotalk",
  wechat: "wechat",
  qq: "tencentqq",
  xiaohongshu: "xiaohongshu",
  douyin: "tiktok",
  douban: "douban",
  zhihu: "zhihu",
  bilibili: "bilibili",
  iqiyi: "iqiyi",
  youku: "youku",
  niconico: "niconico",
  pixiv: "pixiv",
  "netease-music": "neteasecloudmusic",
  gog: "gogdotcom",
  baidu: "baidu",
  bytedance: "bytedance",
  tencent: "tencentqq",
  alibaba: "alibabadotcom",
  aliexpress: "aliexpress",
  pinduoduo: "pinduoduo",
  meituan: "meituan",
  kuaishou: "kuaishou",
  shopee: "shopee",
  shein: "shein",
  temu: "temu",
  "1password": "1password",
  obsidian: "obsidian",
  pypi: "pypi",
  splunk: "splunk",
  sentry: "sentry",
  datadog: "datadog",
  supabase: "supabase",
  linear: "linear",
  raycast: "raycast",
  postman: "postman",
  syncthing: "syncthing",
  nextdns: "nextdns",
  tailscale: "tailscale",
  bitwarden: "bitwarden",
  lastpass: "lastpass",
  speedtest: "speedtest",
  blogspot: "blogger",
  oculus: "meta",
  "icloud-private-relay": "icloud",
  archive: "internetarchive",
  messenger: "messenger",
  threads: "threads",
  bluesky: "bluesky",
  onlyfans: "onlyfans",
  crunchyroll: "crunchyroll",
  deezer: "deezer",
  tidal: "tidal",
  tinder: "tinder",
  snapchat: "snapchat",
  mastodon: "mastodon",
  valorant: "valorant",
  minecraft: "minecraft",
  kick: "kick",
  box: "box",
  skype: "skype",
  nvidia: "nvidia",
  windsurf: "codeium",
  cursor: "cursor",
  xai: "x",
  deepseek: "deepseek",
  mistral: "mistralai",
  anthropic: "anthropic",
  openai: "openai",
  huggingface: "huggingface",
  perplexity: "perplexity",
  copilot: "githubcopilot",
  kimi: "moonshot",
  wps: "wps",
  deepl: "deepl",
  zotero: "zotero",
  lenovo: "lenovo",
  amd: "amd",
  intel: "intel",
  anaconda: "anaconda",
  homebrew: "homebrew",
  letsencrypt: "letsencrypt",
  digicert: "digicert",
  eset: "eset",
  garmin: "garmin",
  arxiv: "arxiv",
  warp: "warp",
  launchdarkly: "launchdarkly",
  ctrip: "tripdotcom",
  doi: "doi",
  duckduckgo: "duckduckgo",
  hcaptcha: "hcaptcha",
  theguardian: "theguardian",
  hp: "hp",
  posthog: "posthog",
  axiom: "axiom",
  revenuecat: "revenuecat",
  arc: "arc",
  brave: "brave",
  typora: "typora",
  airwallex: "airwallex",
  rhino3d: "rhinoceros",
  canva: "canva",
  bbc: "bbc",
  walmart: "walmart",
  heroku: "heroku",
  espn: "espn",
  reuters: "reuters",
  "mail-ru": "maildotru",
  ok: "odnoklassniki",
  "mercado-libre": "mercadolibre",
  "huawei-cloud": "huawei"
};

// Generic functional buckets intentionally keep crisp themed Phosphor icons.
const SKIP_GENERIC_KEYS = new Set([
  "ads",
  "adult",
  "ai-services",
  "academic-research",
  "certificate-authorities",
  "developer-tools",
  "direct-ip",
  "education",
  "government",
  "invalid-host",
  "ip-lookup",
  "ntp",
  "remote-desktop"
]);

// Canonical homepage domains for services whose first TSV suffix is a CDN/API domain.
const FAVICON_DOMAINS = {
  "10jqka": "10jqka.com.cn",
  airwallex: "airwallex.com",
  "aliyun-drive": "alipan.com",
  amap: "amap.com",
  amino: "aminoapps.com",
  axiom: "axiom.co",
  bartender: "macbartender.com",
  bbc: "www.bbc.co.uk",
  bestbuy: "bestbuy.com",
  betano: "betano.com",
  bettertouchtool: "folivora.ai",
  betway: "betway.com",
  "bigo-live": "bigo.tv",
  biorender: "biorender.com",
  blaze: "blaze.com",
  bloomberg: "bloomberg.com",
  "canais-globo": "globoplay.globo.com",
  canva: "canva.com",
  claro: "claro.com.br",
  cleanshot: "cleanshot.com",
  coolapk: "coolapk.com",
  dewu: "dewu.com",
  "dia-browser": "diabrowser.com",
  didi: "didiglobal.com",
  digicert: "digicert.com",
  directvgo: "directvgo.com",
  discoveryplus: "discoveryplus.com",
  dnspod: "dnspod.cn",
  dzen: "dzen.ru",
  economist: "economist.com",
  embl: "ebi.ac.uk",
  eset: "eset.com",
  espn: "espn.com",
  "fdj-united": "fdj.fr",
  "generals-io": "generals.io",
  globoplay: "globoplay.globo.com",
  grindr: "grindr.com",
  hcaptcha: "hcaptcha.com",
  heroku: "heroku.com",
  "huawei-cloud": "huaweicloud.com",
  "io-interactive": "ioi.dk",
  ipsb: "ip.sb",
  iqiyi: "iqiyi.com",
  jd: "www.jd.com",
  keka: "keka.io",
  kinde: "kinde.com",
  kindle: "read.amazon.com",
  kingsoft: "kingsoft.com",
  kraken: "kraken.com",
  launchdarkly: "launchdarkly.com",
  lazada: "lazada.com",
  lesswrong: "lesswrong.com",
  lionsgateplus: "lionsgateplus.com",
  looke: "looke.com.br",
  "mahjong-soul": "mahjongsoul.yo-star.com",
  "mail-ru": "mail.ru",
  manus: "manus.im",
  mathpix: "mathpix.com",
  mathworks: "mathworks.com",
  "mercado-libre": "mercadolibre.com",
  minecraft: "minecraft.net",
  msn: "msn.com",
  netease: "163.com",
  nodeseek: "nodeseek.com",
  ok: "ok.ru",
  okko: "okko.tv",
  olvid: "olvid.io",
  openalex: "openalex.org",
  pinduoduo: "pinduoduo.com",
  "plenty-of-fish": "pof.com",
  "pluto-tv": "pluto.tv",
  privacy: "privacy.com",
  propublica: "propublica.org",
  "qq-music": "y.qq.com",
  quark: "quark.cn",
  questionai: "questionai.com",
  "rakuten-viki": "viki.com",
  reuters: "reuters.com",
  rutube: "rutube.ru",
  shein: "shein.com",
  "shell-shockers": "shellshock.io",
  "super-productivity": "super-productivity.com",
  surge: "nssurge.com",
  "t3-code": "t3.chat",
  temu: "temu.com",
  "tencent-games": "game.qq.com",
  "tencent-video": "v.qq.com",
  typora: "typora.io",
  "vivo-play": "vivo.com.br",
  vkvideo: "vkvideo.ru",
  voot: "voot.com",
  walmart: "walmart.com",
  wargaming: "wargaming.net",
  warnerbrosgames: "wbgames.com",
  wizz: "wizzapp.com",
  wps: "wps.com",
  wsj: "wsj.com",
  youku: "youku.com",
  yy: "yy.com"
};

const MAX_SVG_BYTES = 14000;
const MAX_RASTER_BYTES = 12000;
const MIN_RASTER_BYTES = 120;

function readServiceMetadata() {
  const raw = fs.readFileSync(tsvPath, "utf8");
  const domainsByKey = new Map([["dnspod", ["dnspod.cn"]]]);
  let currentKey = "";
  for (const line of raw.split("\n")) {
    if (line.startsWith("S\t")) {
      const parts = line.split("\t");
      currentKey = parts[1]?.trim() ?? "";
      if (currentKey && !domainsByKey.has(currentKey)) {
        domainsByKey.set(currentKey, []);
      }
      continue;
    }
    if ((line.startsWith("D\t") || line.startsWith("F\t")) && currentKey) {
      const domain = line.slice(2).trim();
      if (domain && domain.includes(".")) {
        const list = domainsByKey.get(currentKey);
        if (list && list.length < 4) list.push(domain);
      }
    }
  }
  return domainsByKey;
}

function sanitizeSvg(raw) {
  let svg = raw
    .replace(/<\?xml[\s\S]*?\?>/gi, "")
    .replace(/<!DOCTYPE[\s\S]*?>/gi, "")
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<script[\s\S]*?<\/script>/gi, "")
    .replace(/\s+on[a-z]+\s*=\s*(?:"[^"]*"|'[^']*')/gi, "")
    .replace(/\r?\n/g, " ")
    .replace(/\s{2,}/g, " ")
    .trim();

  if (!svg.startsWith("<svg") || !svg.endsWith("</svg>")) return null;
  if (svg.includes("data:image/") || svg.includes("<image")) return null;
  if (Buffer.byteLength(svg, "utf8") > MAX_SVG_BYTES) return null;

  // Ensure viewBox exists and remove fixed pixel width/height on root <svg> so
  // <img> scales crisply to any square container.
  const openTagMatch = svg.match(/^<svg\b[^>]*>/i);
  if (!openTagMatch) return null;
  let openTag = openTagMatch[0];
  if (!/viewBox\s*=/i.test(openTag)) {
    const wMatch = openTag.match(/\bwidth\s*=\s*["']([\d.]+)/i);
    const hMatch = openTag.match(/\bheight\s*=\s*["']([\d.]+)/i);
    const w = wMatch ? wMatch[1] : "24";
    const h = hMatch ? hMatch[1] : "24";
    openTag = openTag.replace(/<svg\b/i, `<svg viewBox="0 0 ${w} ${h}"`);
  }
  if (!/xmlns\s*=/i.test(openTag)) {
    openTag = openTag.replace(/<svg\b/i, `<svg xmlns="http://www.w3.org/2000/svg"`);
  }
  openTag = openTag
    .replace(/\s+width\s*=\s*(?:"[^"]*"|'[^']*')/gi, "")
    .replace(/\s+height\s*=\s*(?:"[^"]*"|'[^']*')/gi, "");

  svg = openTag + svg.slice(openTagMatch[0].length);
  return svg;
}

function toDataUri(svg) {
  const encoded = svg
    .replace(/%/g, "%25")
    .replace(/#/g, "%23")
    .replace(/"/g, "'")
    .replace(/</g, "%3C")
    .replace(/>/g, "%3E");
  return `data:image/svg+xml;utf8,${encoded}`;
}

async function fetchSvg(url) {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 8000);
  try {
    const resp = await fetch(url, { signal: controller.signal });
    if (!resp.ok) return null;
    const text = await resp.text();
    return sanitizeSvg(text);
  } catch {
    return null;
  } finally {
    clearTimeout(timeout);
  }
}

async function fetchFaviconDataUri(url, rejectedHashes) {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 8000);
  try {
    const resp = await fetch(url, { signal: controller.signal });
    if (!resp.ok) return null;
    const buf = Buffer.from(await resp.arrayBuffer());
    if (buf.length < MIN_RASTER_BYTES || buf.length > MAX_RASTER_BYTES) return null;
    let mime = "";
    if (buf[0] === 0x89 && buf[1] === 0x50 && buf[2] === 0x4e && buf[3] === 0x47) {
      mime = "image/png";
    } else if (buf[0] === 0xff && buf[1] === 0xd8 && buf[2] === 0xff) {
      mime = "image/jpeg";
    } else {
      return null;
    }
    const hash = crypto.createHash("sha256").update(buf).digest("hex");
    if (rejectedHashes.has(hash)) return null;
    return `data:${mime};base64,${buf.toString("base64")}`;
  } catch {
    return null;
  } finally {
    clearTimeout(timeout);
  }
}

async function detectDefaultFaviconHashes() {
  const hashes = new Set();
  for (const probe of [
    "https://www.google.com/s2/favicons?domain=definitely-does-not-exist-boxfleet-probe.invalid&sz=64",
    "https://www.google.com/s2/favicons?domain=example.invalid&sz=64"
  ]) {
    try {
      const resp = await fetch(probe);
      if (!resp.ok) continue;
      const buf = Buffer.from(await resp.arrayBuffer());
      hashes.add(crypto.createHash("sha256").update(buf).digest("hex"));
    } catch {
      // Ignore network errors during probe.
    }
  }
  return hashes;
}

async function resolveIcon(key, tsvDomains, rejectedHashes) {
  if (SKIP_GENERIC_KEYS.has(key)) return null;

  const candidates = [];
  if (LOBE_SLUGS[key]) {
    for (const slug of LOBE_SLUGS[key]) {
      candidates.push(`${LOBE_BASE}/${slug}.svg`);
    }
  }
  const dashSlugs = DASHBOARD_ALIASES[key] ?? [key];
  for (const slug of dashSlugs) {
    candidates.push(`${DASHBOARD_BASE}/${slug}.svg`);
  }
  const simpleSlug = SIMPLE_ALIASES[key] ?? key.replace(/-/g, "");
  if (simpleSlug) {
    candidates.push(`${SIMPLE_BASE}/${simpleSlug}`);
  }

  for (const url of candidates) {
    const svg = await fetchSvg(url);
    if (svg) return { uri: toDataUri(svg), source: url };
  }

  // Fallback: crisp 64px PNG official brand favicon embedded as base64 data URI.
  const domains = [];
  if (FAVICON_DOMAINS[key]) domains.push(FAVICON_DOMAINS[key]);
  for (const d of tsvDomains) {
    if (!domains.includes(d)) domains.push(d);
  }
  for (const domain of domains.slice(0, 3)) {
    const url = `https://www.google.com/s2/favicons?domain=${encodeURIComponent(domain)}&sz=64`;
    const raster = await fetchFaviconDataUri(url, rejectedHashes);
    if (raster) return { uri: raster, source: "favicon:" + domain };
  }
  return null;
}

async function main() {
  const domainsByKey = readServiceMetadata();
  const keys = Array.from(domainsByKey.keys()).sort();
  const rejectedHashes = await detectDefaultFaviconHashes();
  const icons = {};
  let hitLobe = 0;
  let hitDash = 0;
  let hitSimple = 0;
  let hitFavicon = 0;
  let missed = [];

  const concurrency = 12;
  let cursor = 0;
  async function worker() {
    while (cursor < keys.length) {
      const key = keys[cursor++];
      const result = await resolveIcon(key, domainsByKey.get(key) ?? [], rejectedHashes);
      if (result) {
        icons[key] = result.uri;
        if (result.source.startsWith(LOBE_BASE)) hitLobe++;
        else if (result.source.startsWith(DASHBOARD_BASE)) hitDash++;
        else if (result.source.startsWith("favicon:")) hitFavicon++;
        else hitSimple++;
      } else {
        missed.push(key);
      }
    }
  }
  await Promise.all(Array.from({ length: concurrency }, () => worker()));

  const sortedEntries = Object.entries(icons).sort(([a], [b]) => a.localeCompare(b));
  const lines = [
    "// Generated by web/scripts/fetch-service-icons.mjs — do not edit by hand.",
    "// Brand SVGs and 64px PNG favicons embedded as data URIs (zero runtime external requests).",
    "export const SERVICE_BRAND_ICONS: Readonly<Record<string, string>> = {"
  ];
  for (const [key, uri] of sortedEntries) {
    lines.push(`  ${JSON.stringify(key)}: ${JSON.stringify(uri)},`);
  }
  lines.push("};", "");

  fs.writeFileSync(outPath, lines.join("\n"), "utf8");
  const sizeKb = (fs.statSync(outPath).size / 1024).toFixed(1);
  console.log(
    `Generated ${outPath}: ${sortedEntries.length}/${keys.length} icons (${sizeKb} KB raw) [lobe=${hitLobe}, dashboard=${hitDash}, simple=${hitSimple}, favicon=${hitFavicon}, missed=${missed.length}]`
  );
  if (missed.length > 0) {
    console.log("Missed:", missed.join(", "));
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
