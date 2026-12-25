import {
  AirplaneTiltIcon,
  ChatCircleDotsIcon,
  CloudIcon,
  CodeIcon,
  FilmSlateIcon,
  GameControllerIcon,
  GlobeHemisphereWestIcon,
  GraduationCapIcon,
  HardDrivesIcon,
  HeartIcon,
  LockKeyIcon,
  MagnifyingGlassIcon,
  MusicNotesIcon,
  NewspaperIcon,
  PulseIcon,
  RobotIcon,
  ShieldWarningIcon,
  ShoppingBagIcon,
  SparkleIcon,
  WifiHighIcon
} from "@phosphor-icons/react";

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

/**
 * Renders a bundled colorful brand SVG icon when the service key is known, or
 * a clean category-matched Phosphor fallback for unclassified hosts/IPs.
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
  const uri = SERVICE_BRAND_ICONS[normalized];

  if (uri) {
    const invert = isDark && DARK_INVERT_KEYS.has(normalized);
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
