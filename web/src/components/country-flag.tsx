import { GlobeHemisphereWestIcon } from "@phosphor-icons/react";
import { Combobox } from "@cloudflare/kumo";

export type CountryOption = {
  code: string;
  name: string;
  aliases?: string;
};

export const COUNTRY_OPTIONS: readonly CountryOption[] = [
  { code: "HK", name: "Hong Kong", aliases: "香港" },
  { code: "JP", name: "Japan", aliases: "日本 tokyo osaka" },
  { code: "SG", name: "Singapore", aliases: "新加坡" },
  { code: "US", name: "United States", aliases: "美国 usa" },
  { code: "TW", name: "Taiwan", aliases: "台湾 台北" },
  { code: "KR", name: "South Korea", aliases: "韩国 首尔 seoul" },
  { code: "GB", name: "United Kingdom", aliases: "英国 uk london" },
  { code: "DE", name: "Germany", aliases: "德国 frankfurt" },
  { code: "NL", name: "Netherlands", aliases: "荷兰 amsterdam" },
  { code: "FR", name: "France", aliases: "法国 paris" },
  { code: "CA", name: "Canada", aliases: "加拿大" },
  { code: "AU", name: "Australia", aliases: "澳大利亚 澳洲 sydney" },
  { code: "CN", name: "China", aliases: "中国" },
  { code: "CH", name: "Switzerland", aliases: "瑞士 zurich" },
  { code: "SE", name: "Sweden", aliases: "瑞典 stockholm" },
  { code: "FI", name: "Finland", aliases: "芬兰 helsinki" },
  { code: "NO", name: "Norway", aliases: "挪威" },
  { code: "IE", name: "Ireland", aliases: "爱尔兰 dublin" },
  { code: "LU", name: "Luxembourg", aliases: "卢森堡" },
  { code: "AT", name: "Austria", aliases: "奥地利 vienna" },
  { code: "IT", name: "Italy", aliases: "意大利 milan" },
  { code: "ES", name: "Spain", aliases: "西班牙 madrid" },
  { code: "PL", name: "Poland", aliases: "波兰 warsaw" },
  { code: "RO", name: "Romania", aliases: "罗马尼亚" },
  { code: "BG", name: "Bulgaria", aliases: "保加利亚" },
  { code: "UA", name: "Ukraine", aliases: "乌克兰" },
  { code: "RU", name: "Russia", aliases: "俄罗斯" },
  { code: "TR", name: "Turkey", aliases: "土耳其 istanbul" },
  { code: "AE", name: "United Arab Emirates", aliases: "阿联酋 dubai" },
  { code: "IL", name: "Israel", aliases: "以色列" },
  { code: "IN", name: "India", aliases: "印度 mumbai" },
  { code: "MY", name: "Malaysia", aliases: "马来西亚" },
  { code: "TH", name: "Thailand", aliases: "泰国 bangkok" },
  { code: "VN", name: "Vietnam", aliases: "越南" },
  { code: "PH", name: "Philippines", aliases: "菲律宾" },
  { code: "ID", name: "Indonesia", aliases: "印度尼西亚 印尼" },
  { code: "BR", name: "Brazil", aliases: "巴西 sao paulo" },
  { code: "CL", name: "Chile", aliases: "智利" },
  { code: "MX", name: "Mexico", aliases: "墨西哥" },
  { code: "ZA", name: "South Africa", aliases: "南非" },
  { code: "NZ", name: "New Zealand", aliases: "新西兰" }
];

const countryByCode = new Map(COUNTRY_OPTIONS.map((c) => [c.code, c]));

export function normalizeCountryCode(code?: string | null): string {
  const normalized = (code ?? "").trim().toUpperCase();
  return /^[A-Z]{2}$/.test(normalized) ? normalized : "";
}

export function countryName(code?: string | null): string {
  const normalized = normalizeCountryCode(code);
  if (!normalized) return "";
  return countryByCode.get(normalized)?.name ?? normalized;
}

type FlagSize = "xs" | "sm" | "md" | "lg";

const rectSizeClass: Record<FlagSize, string> = {
  xs: "h-3.5 w-5 rounded-[2px]",
  sm: "h-4 w-6 rounded-[3px]",
  md: "h-5 w-7 rounded-[3px]",
  lg: "h-7 w-10 rounded-sm"
};

const circleSizeClass: Record<FlagSize, string> = {
  xs: "size-4 rounded-full",
  sm: "size-6 rounded-full",
  md: "size-8 rounded-full",
  lg: "size-10 rounded-full"
};

function renderFlagArtwork(code: string) {
  switch (code) {
    case "JP":
      return (
        <>
          <rect width="24" height="16" fill="#FFFFFF" />
          <circle cx="12" cy="8" r="4.5" fill="#BC002D" />
        </>
      );
    case "HK":
      return (
        <>
          <rect width="24" height="16" fill="#DE2910" />
          <g fill="#FFFFFF" transform="translate(12 8)">
            <ellipse cx="0" cy="-3.1" rx="1.1" ry="2.2" />
            <ellipse cx="0" cy="-3.1" rx="1.1" ry="2.2" transform="rotate(72)" />
            <ellipse cx="0" cy="-3.1" rx="1.1" ry="2.2" transform="rotate(144)" />
            <ellipse cx="0" cy="-3.1" rx="1.1" ry="2.2" transform="rotate(216)" />
            <ellipse cx="0" cy="-3.1" rx="1.1" ry="2.2" transform="rotate(288)" />
          </g>
        </>
      );
    case "SG":
      return (
        <>
          <rect width="24" height="8" fill="#EF3340" />
          <rect y="8" width="24" height="8" fill="#FFFFFF" />
          <circle cx="6.2" cy="4" r="2.6" fill="#FFFFFF" />
          <circle cx="7.2" cy="4" r="2.2" fill="#EF3340" />
          <circle cx="8.8" cy="2.6" r="0.6" fill="#FFFFFF" />
          <circle cx="10.2" cy="3.6" r="0.6" fill="#FFFFFF" />
          <circle cx="9.6" cy="5.2" r="0.6" fill="#FFFFFF" />
          <circle cx="8.0" cy="5.2" r="0.6" fill="#FFFFFF" />
        </>
      );
    case "US":
      return (
        <>
          <rect width="24" height="16" fill="#FFFFFF" />
          <rect y="0" width="24" height="1.6" fill="#B22234" />
          <rect y="3.2" width="24" height="1.6" fill="#B22234" />
          <rect y="6.4" width="24" height="1.6" fill="#B22234" />
          <rect y="9.6" width="24" height="1.6" fill="#B22234" />
          <rect y="12.8" width="24" height="1.6" fill="#B22234" />
          <rect y="14.6" width="24" height="1.4" fill="#B22234" />
          <rect width="10.5" height="8.6" fill="#3C3B6E" />
          <g fill="#FFFFFF">
            <circle cx="2.2" cy="2" r="0.55" />
            <circle cx="5.2" cy="2" r="0.55" />
            <circle cx="8.2" cy="2" r="0.55" />
            <circle cx="3.7" cy="4.2" r="0.55" />
            <circle cx="6.7" cy="4.2" r="0.55" />
            <circle cx="2.2" cy="6.4" r="0.55" />
            <circle cx="5.2" cy="6.4" r="0.55" />
            <circle cx="8.2" cy="6.4" r="0.55" />
          </g>
        </>
      );
    case "TW":
      return (
        <>
          <rect width="24" height="16" fill="#FE0000" />
          <rect width="12" height="8" fill="#000095" />
          <circle cx="6" cy="4" r="2.2" fill="#FFFFFF" />
          <circle cx="6" cy="4" r="1.4" fill="#000095" />
          <circle cx="6" cy="4" r="1.05" fill="#FFFFFF" />
        </>
      );
    case "KR":
      return (
        <>
          <rect width="24" height="16" fill="#FFFFFF" />
          <circle cx="12" cy="8" r="3.8" fill="#CD2E3A" />
          <path d="M8.2 8a3.8 3.8 0 0 0 7.6 0a1.9 1.9 0 0 1-3.8 0a1.9 1.9 0 0 0-3.8 0z" fill="#0047A0" />
          <g stroke="#111111" strokeWidth="1.1">
            <line x1="4" y1="4.8" x2="6.6" y2="2.4" />
            <line x1="17.4" y1="2.4" x2="20" y2="4.8" />
            <line x1="4" y1="11.2" x2="6.6" y2="13.6" />
            <line x1="17.4" y1="13.6" x2="20" y2="11.2" />
          </g>
        </>
      );
    case "GB":
      return (
        <>
          <rect width="24" height="16" fill="#012169" />
          <path d="M0 0L24 16M24 0L0 16" stroke="#FFFFFF" strokeWidth="3.2" />
          <path d="M0 0L24 16M24 0L0 16" stroke="#C8102E" strokeWidth="1.6" />
          <path d="M12 0V16M0 8H24" stroke="#FFFFFF" strokeWidth="5" />
          <path d="M12 0V16M0 8H24" stroke="#C8102E" strokeWidth="3" />
        </>
      );
    case "DE":
      return (
        <>
          <rect width="24" height="5.34" fill="#111111" />
          <rect y="5.34" width="24" height="5.33" fill="#DD0000" />
          <rect y="10.67" width="24" height="5.33" fill="#FFCE00" />
        </>
      );
    case "NL":
      return (
        <>
          <rect width="24" height="5.34" fill="#AE1C28" />
          <rect y="5.34" width="24" height="5.33" fill="#FFFFFF" />
          <rect y="10.67" width="24" height="5.33" fill="#21468B" />
        </>
      );
    case "LU":
      return (
        <>
          <rect width="24" height="5.34" fill="#ED2939" />
          <rect y="5.34" width="24" height="5.33" fill="#FFFFFF" />
          <rect y="10.67" width="24" height="5.33" fill="#00A1DE" />
        </>
      );
    case "FR":
      return (
        <>
          <rect width="8" height="16" fill="#002395" />
          <rect x="8" width="8" height="16" fill="#FFFFFF" />
          <rect x="16" width="8" height="16" fill="#ED2939" />
        </>
      );
    case "IT":
      return (
        <>
          <rect width="8" height="16" fill="#009246" />
          <rect x="8" width="8" height="16" fill="#FFFFFF" />
          <rect x="16" width="8" height="16" fill="#CE2B37" />
        </>
      );
    case "IE":
      return (
        <>
          <rect width="8" height="16" fill="#169B62" />
          <rect x="8" width="8" height="16" fill="#FFFFFF" />
          <rect x="16" width="8" height="16" fill="#FF883E" />
        </>
      );
    case "RO":
      return (
        <>
          <rect width="8" height="16" fill="#002B7F" />
          <rect x="8" width="8" height="16" fill="#FCD116" />
          <rect x="16" width="8" height="16" fill="#CE1126" />
        </>
      );
    case "CA":
      return (
        <>
          <rect width="6" height="16" fill="#FF0000" />
          <rect x="6" width="12" height="16" fill="#FFFFFF" />
          <rect x="18" width="6" height="16" fill="#FF0000" />
          <path d="M12 3.5L13.2 6.8L15.6 6.2L14.5 9.2L15.8 10L12.7 10.6V12.8H11.3V10.6L8.2 10L9.5 9.2L8.4 6.2L10.8 6.8Z" fill="#FF0000" />
        </>
      );
    case "AU":
    case "NZ":
      return (
        <>
          <rect width="24" height="16" fill="#012169" />
          <path d="M0 0L11 7.5M11 0L0 7.5" stroke="#FFFFFF" strokeWidth="1.6" />
          <path d="M5.5 0V7.5M0 3.75H11" stroke="#FFFFFF" strokeWidth="2.4" />
          <path d="M5.5 0V7.5M0 3.75H11" stroke="#C8102E" strokeWidth="1.3" />
          <circle cx="18" cy="4.5" r="1" fill={code === "NZ" ? "#CC142B" : "#FFFFFF"} />
          <circle cx="20.5" cy="7.5" r="0.9" fill={code === "NZ" ? "#CC142B" : "#FFFFFF"} />
          <circle cx="17.5" cy="11.5" r="1.1" fill={code === "NZ" ? "#CC142B" : "#FFFFFF"} />
          <circle cx="15" cy="8" r="0.8" fill={code === "NZ" ? "#CC142B" : "#FFFFFF"} />
        </>
      );
    case "CN":
      return (
        <>
          <rect width="24" height="16" fill="#DE2910" />
          <circle cx="5.2" cy="4.8" r="2.1" fill="#FFDE00" />
          <circle cx="9.2" cy="2.6" r="0.65" fill="#FFDE00" />
          <circle cx="10.4" cy="4.4" r="0.65" fill="#FFDE00" />
          <circle cx="10.2" cy="6.6" r="0.65" fill="#FFDE00" />
          <circle cx="8.8" cy="8.0" r="0.65" fill="#FFDE00" />
        </>
      );
    case "CH":
      return (
        <>
          <rect width="24" height="16" fill="#D52B1E" />
          <rect x="10.3" y="3.5" width="3.4" height="9" fill="#FFFFFF" />
          <rect x="7.5" y="6.3" width="9" height="3.4" fill="#FFFFFF" />
        </>
      );
    case "SE":
      return (
        <>
          <rect width="24" height="16" fill="#006AA7" />
          <rect x="7" width="3" height="16" fill="#FECC00" />
          <rect y="6.5" width="24" height="3" fill="#FECC00" />
        </>
      );
    case "FI":
      return (
        <>
          <rect width="24" height="16" fill="#FFFFFF" />
          <rect x="7" width="3.4" height="16" fill="#003580" />
          <rect y="6.3" width="24" height="3.4" fill="#003580" />
        </>
      );
    case "NO":
      return (
        <>
          <rect width="24" height="16" fill="#BA0C2F" />
          <rect x="6.5" width="4" height="16" fill="#FFFFFF" />
          <rect y="6" width="24" height="4" fill="#FFFFFF" />
          <rect x="7.5" width="2" height="16" fill="#00205B" />
          <rect y="7" width="24" height="2" fill="#00205B" />
        </>
      );
    case "AT":
      return (
        <>
          <rect width="24" height="5.34" fill="#ED2939" />
          <rect y="5.34" width="24" height="5.33" fill="#FFFFFF" />
          <rect y="10.67" width="24" height="5.33" fill="#ED2939" />
        </>
      );
    case "ES":
      return (
        <>
          <rect width="24" height="4" fill="#AA151B" />
          <rect y="4" width="24" height="8" fill="#F1BF00" />
          <rect y="12" width="24" height="4" fill="#AA151B" />
        </>
      );
    case "PL":
      return (
        <>
          <rect width="24" height="8" fill="#FFFFFF" />
          <rect y="8" width="24" height="8" fill="#DC143C" />
        </>
      );
    case "ID":
      return (
        <>
          <rect width="24" height="8" fill="#CE1126" />
          <rect y="8" width="24" height="8" fill="#FFFFFF" />
        </>
      );
    case "UA":
      return (
        <>
          <rect width="24" height="8" fill="#005BBB" />
          <rect y="8" width="24" height="8" fill="#FFD500" />
        </>
      );
    case "RU":
      return (
        <>
          <rect width="24" height="5.34" fill="#FFFFFF" />
          <rect y="5.34" width="24" height="5.33" fill="#0039A6" />
          <rect y="10.67" width="24" height="5.33" fill="#D52B1E" />
        </>
      );
    case "BG":
      return (
        <>
          <rect width="24" height="5.34" fill="#FFFFFF" />
          <rect y="5.34" width="24" height="5.33" fill="#00966E" />
          <rect y="10.67" width="24" height="5.33" fill="#D62612" />
        </>
      );
    case "TR":
      return (
        <>
          <rect width="24" height="16" fill="#E30A17" />
          <circle cx="9.8" cy="8" r="3.8" fill="#FFFFFF" />
          <circle cx="11" cy="8" r="3" fill="#E30A17" />
          <circle cx="14.5" cy="8" r="1.2" fill="#FFFFFF" />
        </>
      );
    case "VN":
      return (
        <>
          <rect width="24" height="16" fill="#DA251D" />
          <polygon points="12,3.6 13.2,7.1 16.9,7.1 13.9,9.3 15,12.8 12,10.6 9,12.8 10.1,9.3 7.1,7.1 10.8,7.1" fill="#FFFF00" />
        </>
      );
    case "TH":
      return (
        <>
          <rect width="24" height="2.67" fill="#A51931" />
          <rect y="2.67" width="24" height="2.67" fill="#FFFFFF" />
          <rect y="5.34" width="24" height="5.32" fill="#2D2A4A" />
          <rect y="10.66" width="24" height="2.67" fill="#FFFFFF" />
          <rect y="13.33" width="24" height="2.67" fill="#A51931" />
        </>
      );
    case "MY":
      return (
        <>
          <rect width="24" height="16" fill="#FFFFFF" />
          <rect y="0" width="24" height="2.3" fill="#CC0001" />
          <rect y="4.6" width="24" height="2.3" fill="#CC0001" />
          <rect y="9.2" width="24" height="2.3" fill="#CC0001" />
          <rect y="13.7" width="24" height="2.3" fill="#CC0001" />
          <rect width="12" height="9.2" fill="#010066" />
          <circle cx="5.2" cy="4.6" r="2.7" fill="#FFCC00" />
          <circle cx="6.2" cy="4.6" r="2.2" fill="#010066" />
          <circle cx="8.6" cy="4.6" r="1.1" fill="#FFCC00" />
        </>
      );
    case "IN":
      return (
        <>
          <rect width="24" height="5.34" fill="#FF9933" />
          <rect y="5.34" width="24" height="5.33" fill="#FFFFFF" />
          <rect y="10.67" width="24" height="5.33" fill="#138808" />
          <circle cx="12" cy="8" r="1.9" fill="none" stroke="#000080" strokeWidth="0.9" />
        </>
      );
    case "BR":
      return (
        <>
          <rect width="24" height="16" fill="#009B3A" />
          <polygon points="12,2.2 21.2,8 12,13.8 2.8,8" fill="#FFDF00" />
          <circle cx="12" cy="8" r="3.1" fill="#002776" />
        </>
      );
    case "AE":
      return (
        <>
          <rect x="6" width="18" height="5.34" fill="#00732F" />
          <rect x="6" y="5.34" width="18" height="5.33" fill="#FFFFFF" />
          <rect x="6" y="10.67" width="18" height="5.33" fill="#111111" />
          <rect width="6" height="16" fill="#FF0000" />
        </>
      );
    case "IL":
      return (
        <>
          <rect width="24" height="16" fill="#FFFFFF" />
          <rect y="1.8" width="24" height="2.1" fill="#0038B8" />
          <rect y="12.1" width="24" height="2.1" fill="#0038B8" />
          <polygon points="12,5.1 14.6,9.7 9.4,9.7" fill="none" stroke="#0038B8" strokeWidth="0.9" />
          <polygon points="12,10.9 14.6,6.3 9.4,6.3" fill="none" stroke="#0038B8" strokeWidth="0.9" />
        </>
      );
    case "PH":
      return (
        <>
          <rect width="24" height="8" fill="#0038A8" />
          <rect y="8" width="24" height="8" fill="#CE1126" />
          <polygon points="0,0 10.5,8 0,16" fill="#FFFFFF" />
          <circle cx="3.8" cy="8" r="1.8" fill="#FCD116" />
        </>
      );
    case "MX":
      return (
        <>
          <rect width="8" height="16" fill="#006847" />
          <rect x="8" width="8" height="16" fill="#FFFFFF" />
          <rect x="16" width="8" height="16" fill="#CE1126" />
          <circle cx="12" cy="8" r="1.8" fill="#8C5A2B" />
        </>
      );
    case "CL":
      return (
        <>
          <rect width="24" height="8" fill="#FFFFFF" />
          <rect y="8" width="24" height="8" fill="#D52B1E" />
          <rect width="8" height="8" fill="#0039A6" />
          <circle cx="4" cy="4" r="1.4" fill="#FFFFFF" />
        </>
      );
    case "ZA":
      return (
        <>
          <rect width="24" height="8" fill="#E03C31" />
          <rect y="8" width="24" height="8" fill="#001489" />
          <path d="M0 0L10.5 8L0 16M10.5 8H24" stroke="#FFFFFF" strokeWidth="4.6" fill="none" />
          <path d="M0 0L10.5 8L0 16M10.5 8H24" stroke="#007749" strokeWidth="2.8" fill="none" />
          <polygon points="0,2.5 7,8 0,13.5" fill="#111111" />
        </>
      );
    default:
      return null;
  }
}

export function CountryFlag({
  code,
  size = "sm",
  shape = "rect",
  showFallback = false,
  className = ""
}: {
  code?: string | null;
  size?: FlagSize;
  shape?: "rect" | "circle";
  showFallback?: boolean;
  className?: string;
}) {
  const normalized = normalizeCountryCode(code);
  const frameClass = shape === "circle" ? circleSizeClass[size] : rectSizeClass[size];

  if (!normalized) {
    if (!showFallback) return null;
    return (
      <span
        aria-hidden="true"
        className={`inline-flex shrink-0 items-center justify-center bg-kumo-tint text-kumo-subtle ring-1 ring-kumo-hairline ${frameClass} ${className}`}
      >
        <GlobeHemisphereWestIcon className={size === "lg" ? "size-5" : size === "md" ? "size-4" : "size-3.5"} />
      </span>
    );
  }

  const artwork = renderFlagArtwork(normalized);
  if (!artwork) {
    return (
      <span
        title={countryName(normalized)}
        aria-label={countryName(normalized)}
        className={`inline-flex shrink-0 items-center justify-center bg-kumo-tint font-mono text-[10px] font-semibold tracking-tight text-kumo-default ring-1 ring-kumo-hairline ${frameClass} ${className}`}
      >
        {normalized}
      </span>
    );
  }

  return (
    <span
      title={countryName(normalized)}
      aria-label={countryName(normalized)}
      className={`inline-flex shrink-0 items-center justify-center overflow-hidden ring-1 ring-kumo-hairline ${frameClass} ${className}`}
    >
      <svg viewBox="0 0 24 16" className="h-full w-full" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
        {artwork}
      </svg>
    </span>
  );
}

type CountryChoice = {
  code: string;
  name: string;
  searchText: string;
};

const NONE_COUNTRY: CountryChoice = {
  code: "",
  name: "No region",
  searchText: "none clear no region"
};

const countryChoices: CountryChoice[] = [
  NONE_COUNTRY,
  ...COUNTRY_OPTIONS.map((c) => ({
    code: c.code,
    name: c.name,
    searchText: `${c.code} ${c.name} ${c.aliases ?? ""}`.trim()
  }))
];

export function CountrySelect({
  value,
  onChange,
  label = "Region",
  description,
  placeholder = "Select region (optional)",
  triggerClassName
}: {
  value: string;
  onChange: (code: string) => void;
  label?: string;
  description?: string;
  placeholder?: string;
  triggerClassName?: string;
}) {
  const normalized = normalizeCountryCode(value);
  const selected =
    countryChoices.find((item) => item.code === normalized) ??
    (normalized
      ? { code: normalized, name: normalized, searchText: normalized }
      : NONE_COUNTRY);

  return (
    <Combobox<CountryChoice>
      label={label}
      description={description}
      items={countryChoices}
      value={selected}
      onValueChange={(next) => onChange((next as CountryChoice | null)?.code ?? "")}
      itemToStringLabel={(item) => item.searchText}
      isItemEqualToValue={(a, b) => a.code === b.code}
    >
      <Combobox.TriggerValue placeholder={placeholder} className={triggerClassName}>
        {(item: CountryChoice | null) =>
          item && item.code ? (
            <span className="inline-flex min-w-0 items-center gap-2">
              <CountryFlag code={item.code} size="xs" />
              <span className="truncate text-kumo-default">{item.name}</span>
              <span className="shrink-0 font-mono text-xs text-kumo-subtle">{item.code}</span>
            </span>
          ) : (
            <span className="text-kumo-subtle">{placeholder}</span>
          )
        }
      </Combobox.TriggerValue>
      <Combobox.Content>
        <Combobox.Input placeholder="Search country or code (e.g. JP, 香港)" />
        <Combobox.Empty>No matching region</Combobox.Empty>
        <Combobox.List>
          {(item: CountryChoice) => (
            <Combobox.Item key={item.code || "__none__"} value={item}>
              {item.code ? (
                <span className="flex min-w-0 flex-1 items-center justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-2">
                    <CountryFlag code={item.code} size="xs" />
                    <span className="truncate text-kumo-default">{item.name}</span>
                  </span>
                  <span className="shrink-0 font-mono text-xs text-kumo-subtle">{item.code}</span>
                </span>
              ) : (
                <span className="text-kumo-subtle">{item.name}</span>
              )}
            </Combobox.Item>
          )}
        </Combobox.List>
      </Combobox.Content>
    </Combobox>
  );
}
