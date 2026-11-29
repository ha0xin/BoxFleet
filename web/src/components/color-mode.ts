export type ColorMode = "light" | "dark";

const colorModeStorageKey = "boxfleet.colorMode";

function storedColorMode(): ColorMode | null {
  try {
    const mode = localStorage.getItem(colorModeStorageKey);
    return mode === "light" || mode === "dark" ? mode : null;
  } catch {
    return null;
  }
}

function systemColorMode(): ColorMode {
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

function applyColorMode(mode: ColorMode, override: ColorMode | null): void {
  document.documentElement.dataset.mode = mode;
  const meta = document.querySelector('meta[name="color-scheme"]');
  if (meta) meta.setAttribute("content", override ?? "light dark");
}

export function initializeColorMode(): () => void {
  const colorSchemeQuery = window.matchMedia("(prefers-color-scheme: dark)");
  const syncColorMode = () => {
    const stored = storedColorMode();
    applyColorMode(stored ?? (colorSchemeQuery.matches ? "dark" : "light"), stored);
  };
  const handleStorage = (event: StorageEvent) => {
    if (event.key === null || event.key === colorModeStorageKey) syncColorMode();
  };

  syncColorMode();
  colorSchemeQuery.addEventListener("change", syncColorMode);
  window.addEventListener("storage", handleStorage);
  return () => {
    colorSchemeQuery.removeEventListener("change", syncColorMode);
    window.removeEventListener("storage", handleStorage);
  };
}

export function toggleColorMode(): ColorMode {
  const current = document.documentElement.dataset.mode === "dark" ? "dark" : "light";
  const target: ColorMode = current === "dark" ? "light" : "dark";
  const matchesSystem = target === systemColorMode();
  const nextOverride = matchesSystem ? null : target;
  try {
    if (nextOverride) {
      localStorage.setItem(colorModeStorageKey, nextOverride);
    } else {
      localStorage.removeItem(colorModeStorageKey);
    }
  } catch {
    // Still apply the theme in-memory when storage is blocked.
  }
  applyColorMode(target, nextOverride);
  return target;
}
