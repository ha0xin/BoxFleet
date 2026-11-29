import fs from "node:fs";
import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const apiPort = Number(process.env.BOXFLEET_E2E_SERVER_PORT ?? "18081");

/**
 * Rewrites barrel imports from `@phosphor-icons/react` (in both app code and
 * `@cloudflare/kumo`) to direct per-icon CSR subpaths so Vite does not parse
 * ~3,000 unused icon modules on every build and test run.
 */
function phosphorDirectImports(): Plugin {
  const csrDir = path.resolve(__dirname, "node_modules/@phosphor-icons/react/dist/csr");
  const csrIcons = new Set(
    fs.existsSync(csrDir)
      ? fs.readdirSync(csrDir)
          .filter((name) => name.endsWith(".es.js"))
          .map((name) => name.slice(0, -".es.js".length))
      : []
  );
  const importRe = /import\s+(?!type\b)\{([^}]+)\}\s+from\s+["']@phosphor-icons\/react["'];?/g;

  return {
    name: "boxfleet-phosphor-direct-imports",
    enforce: "pre",
    transform(code, id) {
      if (!code.includes("@phosphor-icons/react") || !/\.[cm]?[jt]sx?(\?|$)/.test(id)) {
        return null;
      }
      let changed = false;
      const next = code.replace(importRe, (full, body: string) => {
        const lines: string[] = [];
        const fallback: string[] = [];
        for (const raw of body.split(",")) {
          const spec = raw.trim();
          if (!spec) continue;
          if (spec.startsWith("type ")) {
            lines.push(`import type { ${spec.slice(5).trim()} } from "@phosphor-icons/react";`);
            continue;
          }
          const imported = spec.split(/\s+as\s+/)[0].trim();
          const base = imported.endsWith("Icon") ? imported.slice(0, -4) : imported;
          if (csrIcons.has(base)) {
            lines.push(`import { ${spec} } from "@phosphor-icons/react/dist/icons/${base}";`);
          } else if (imported === "IconContext") {
            lines.push(`import { ${spec} } from "@phosphor-icons/react/dist/lib/context";`);
          } else if (imported === "IconBase") {
            lines.push(`import { ${spec} } from "@phosphor-icons/react/dist/lib/IconBase";`);
          } else {
            fallback.push(spec);
          }
        }
        if (lines.length === 0) return full;
        if (fallback.length > 0) {
          lines.push(`import { ${fallback.join(", ")} } from "@phosphor-icons/react";`);
        }
        changed = true;
        return lines.join("\n");
      });
      return changed ? { code: next, map: null } : null;
    }
  };
}

export default defineConfig({
  // The server may mount the admin UI behind a secret path prefix. Relative
  // production asset URLs keep lazy CSS chunks and Monaco workers under that
  // runtime mount instead of leaking back to the public /admin path.
  base: "./",
  plugins: [phosphorDirectImports(), tailwindcss(), react()],
  resolve: {
    alias: [
      // monaco-yaml's worker manager still imports Monaco's documented ESM path;
      // Monaco 0.56's export map no longer exposes that spelling to Vite.
      {
        find: /^monaco-editor\/esm\/vs\/(.*)$/,
        replacement: path.resolve(__dirname, "node_modules/monaco-editor/esm/vs/$1")
      },
      { find: "@", replacement: path.resolve(__dirname, "./src") }
    ]
  },
  build: {
    outDir: "../internal/server/webui/assets/generated",
    emptyOutDir: true
  },
  server: {
    proxy: {
      "/api": `http://127.0.0.1:${apiPort}`
    }
  }
});
