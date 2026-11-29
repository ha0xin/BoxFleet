import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

const apiPort = Number(process.env.BOXFLEET_E2E_SERVER_PORT ?? "18081");

export default defineConfig({
  // The server may mount the admin UI behind a secret path prefix. Relative
  // production asset URLs keep lazy CSS chunks and Monaco workers under that
  // runtime mount instead of leaking back to the public /admin path.
  base: "./",
  plugins: [tailwindcss(), react()],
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
