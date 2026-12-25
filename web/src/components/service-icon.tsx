import { useEffect, useState } from "react";
import {
  AirplaneTiltIcon,
  BankIcon,
  ChatCircleDotsIcon,
  ClockIcon,
  CloudIcon,
  CodeIcon,
  DesktopIcon,
  FilmSlateIcon,
  GameControllerIcon,
  GlobeHemisphereWestIcon,
  GraduationCapIcon,
  HardDrivesIcon,
  HeartIcon,
  LockKeyIcon,
  MagnifyingGlassIcon,
  MapPinIcon,
  MusicNotesIcon,
  NewspaperIcon,
  ProhibitIcon,
  PulseIcon,
  RobotIcon,
  ShieldCheckIcon,
  ShieldWarningIcon,
  ShoppingBagIcon,
  SparkleIcon,
  WifiHighIcon
} from "@phosphor-icons/react";

import { useOptionalAdminApi } from "@/admin/api";
import type { AdminRequest } from "@/admin/api";
import { useIsDarkMode } from "./chart/use-color-mode";
import { SERVICE_BRAND_ICONS } from "./service-icons.generated";

// Monochrome dark brand SVGs that invert cleanly in dark mode so they remain
// crisp against dark Kumo surfaces.
const DARK_INVERT_KEYS = new Set([
  "openai",
  "github",
  "cursor",
  "windsurf",
  "copilot",
  "apple",
  "apple-update",
  "apple-intelligence",
  "twitter",
  "xai",
  "notion",
  "vercel",
  "threads",
  "uber",
  "tiktok",
  "douyin",
  "medium",
  "archive",
  "xbox",
  "playstation",
  "steam",
  "linear",
  "raycast",
  "obsidian",
  "amd"
]);

function renderFallbackIcon(serviceKey: string, category: string, className: string) {
  const key = serviceKey.toLowerCase();
  const cat = category.toLowerCase();
  if (cat === "ai" || key.includes("openai") || key.includes("claude") || key.includes("gemini")) {
    return <RobotIcon className={className} weight="duotone" />;
  }
  if (cat === "direct-ip" || key === "direct-ip") return <HardDrivesIcon className={className} weight="duotone" />;
  if (cat === "invalid" || key === "invalid-host") return <ProhibitIcon className={className} weight="duotone" />;
  if (key === "ntp") return <ClockIcon className={className} weight="duotone" />;
  if (key === "ip-lookup" || key === "ipsb") return <MapPinIcon className={className} weight="duotone" />;
  if (key === "certificate-authorities") return <ShieldCheckIcon className={className} weight="duotone" />;
  if (key === "remote-desktop") return <DesktopIcon className={className} weight="duotone" />;
  if (cat === "finance") return <BankIcon className={className} weight="duotone" />;
  if (cat === "dns") return <WifiHighIcon className={className} weight="duotone" />;
  if (cat === "ads" || cat === "adult" || cat === "gambling") return <ShieldWarningIcon className={className} weight="duotone" />;
  if (cat === "security") return <LockKeyIcon className={className} weight="duotone" />;
  if (cat === "dating") return <HeartIcon className={className} weight="duotone" />;
  if (cat === "developer") return <CodeIcon className={className} weight="duotone" />;
  if (cat === "video") return <FilmSlateIcon className={className} weight="duotone" />;
  if (cat === "music") return <MusicNotesIcon className={className} weight="duotone" />;
  if (cat === "messaging" || cat === "social") return <ChatCircleDotsIcon className={className} weight="duotone" />;
  if (cat === "search") return <MagnifyingGlassIcon className={className} weight="duotone" />;
  if (cat === "gaming") return <GameControllerIcon className={className} weight="duotone" />;
  if (cat === "shopping") return <ShoppingBagIcon className={className} weight="duotone" />;
  if (cat === "news" || cat === "reference") return <NewspaperIcon className={className} weight="duotone" />;
  if (cat === "education") return <GraduationCapIcon className={className} weight="duotone" />;
  if (cat === "travel") return <AirplaneTiltIcon className={className} weight="duotone" />;
  if (cat === "diagnostics") return <PulseIcon className={className} weight="duotone" />;
  if (cat === "cloud" || cat === "cdn" || cat === "storage") return <CloudIcon className={className} weight="duotone" />;
  if (cat === "productivity") return <SparkleIcon className={className} weight="duotone" />;
  return <GlobeHemisphereWestIcon className={className} weight="duotone" />;
}

export type ServiceIconSize = "xs" | "sm" | "md";

const boxClass: Record<ServiceIconSize, string> = {
  xs: "size-5 rounded-md",
  sm: "size-7 rounded-lg",
  md: "size-10 rounded-xl"
};

const imgClass: Record<ServiceIconSize, string> = {
  xs: "size-3.5",
  sm: "size-4.5",
  md: "size-6"
};

const fallbackClass: Record<ServiceIconSize, string> = {
  xs: "size-3.5",
  sm: "size-4",
  md: "size-5"
};

const DOMAIN_RE = /^[a-z0-9-]+(?:\.[a-z0-9-]+)+$/;
const IPV4_RE = /^\d{1,3}(?:\.\d{1,3}){3}$/;

function looksLikePublicDomain(key: string): boolean {
  return key.length > 0 && key.length <= 253 && DOMAIN_RE.test(key) && !IPV4_RE.test(key);
}

// Client-side micro-batcher for server-proxied favicons on unclassified domains.
// Collects visible domains over a 40ms window and issues a single authenticated
// request to /api/admin/network-events/favicons, keeping browser requests zero-3P.
const dynamicFaviconCache = new Map<string, string | null>();
const pendingFaviconHosts = new Set<string>();
const inflightFaviconHosts = new Set<string>();
const faviconListeners = new Map<string, Set<() => void>>();
let flushTimer: number | null = null;
let activeRequest: AdminRequest | null = null;

function notifyFaviconHost(host: string) {
  const listeners = faviconListeners.get(host);
  if (!listeners) return;
  for (const fn of listeners) fn();
}

function flushFaviconBatch() {
  flushTimer = null;
  const req = activeRequest;
  if (!req || pendingFaviconHosts.size === 0) return;

  const batch = Array.from(pendingFaviconHosts).slice(0, 40);
  for (const h of batch) {
    pendingFaviconHosts.delete(h);
    inflightFaviconHosts.add(h);
  }
  if (pendingFaviconHosts.size > 0) {
    flushTimer = window.setTimeout(flushFaviconBatch, 40);
  }

  const url = `/api/admin/network-events/favicons?hosts=${encodeURIComponent(batch.join(","))}`;
  void req<{ icons?: Record<string, string> }>(url)
    .then((res) => {
      const icons = res?.icons ?? {};
      for (const h of batch) {
        inflightFaviconHosts.delete(h);
        dynamicFaviconCache.set(h, icons[h] || null);
        notifyFaviconHost(h);
      }
    })
    .catch(() => {
      for (const h of batch) {
        inflightFaviconHosts.delete(h);
        dynamicFaviconCache.set(h, null);
        notifyFaviconHost(h);
      }
    });
}

function useDynamicFavicon(domain: string, enabled: boolean): string | null {
  const api = useOptionalAdminApi();
  const [, setTick] = useState(0);

  useEffect(() => {
    if (!enabled || !api?.request) return;
    if (dynamicFaviconCache.has(domain)) return;

    activeRequest = api.request;
    let listeners = faviconListeners.get(domain);
    if (!listeners) {
      listeners = new Set();
      faviconListeners.set(domain, listeners);
    }
    const listener = () => setTick((v) => v + 1);
    listeners.add(listener);

    if (!inflightFaviconHosts.has(domain)) {
      pendingFaviconHosts.add(domain);
      if (flushTimer === null) {
        flushTimer = window.setTimeout(flushFaviconBatch, 40);
      }
    }

    return () => {
      listeners?.delete(listener);
      if (listeners && listeners.size === 0) {
        faviconListeners.delete(domain);
      }
    };
  }, [api, domain, enabled]);

  if (!enabled) return null;
  return dynamicFaviconCache.get(domain) ?? null;
}

/**
 * Renders a bundled colorful brand icon when the service key is known, falls
 * back to the server-cached favicon proxy for unclassified public domains, and
 * uses a clean category-matched Phosphor icon otherwise.
 */
export function ServiceIcon({
  serviceKey,
  category = "",
  size = "md",
  className = ""
}: {
  serviceKey: string;
  category?: string;
  size?: ServiceIconSize;
  className?: string;
}) {
  const isDark = useIsDarkMode();
  const normalized = serviceKey.trim().toLowerCase();
  const bundledUri = SERVICE_BRAND_ICONS[normalized];
  const shouldFetchFavicon = !bundledUri && looksLikePublicDomain(normalized);
  const dynamicUri = useDynamicFavicon(normalized, shouldFetchFavicon);
  const uri = bundledUri || dynamicUri;

  if (uri) {
    const invert = Boolean(bundledUri) && isDark && DARK_INVERT_KEYS.has(normalized);
    return (
      <span
        aria-hidden="true"
        className={`inline-flex shrink-0 items-center justify-center bg-kumo-base ring-1 ring-kumo-hairline ${boxClass[size]} ${className}`}
      >
        <img
          src={uri}
          alt=""
          loading="lazy"
          decoding="async"
          className={`object-contain ${imgClass[size]} ${invert ? "invert" : ""}`}
        />
      </span>
    );
  }

  return (
    <span
      aria-hidden="true"
      className={`inline-flex shrink-0 items-center justify-center bg-kumo-tint text-kumo-subtle ring-1 ring-kumo-hairline ${boxClass[size]} ${className}`}
    >
      {renderFallbackIcon(normalized, category, fallbackClass[size])}
    </span>
  );
}
