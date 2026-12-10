/// <reference types="vitest/config" />
import { readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";
import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vite";
import compression from "vite-plugin-compression2";
import serverTypes from "./shared/server-types.json" with { type: "json" };

// `vite preview` serves the production CSP from public/_headers, pointed at the
// API it was built for, so the browser e2e exercises the real policy.
const csp = readFileSync("public/_headers", "utf8").match(/Content-Security-Policy: (.+)/)?.[1] ?? "";
const apiOrigin = new URL(process.env.VITE_API_BASE_URL ?? "https://api.serversnag.com").origin;
// The static host sends no response headers, so every built page carries the
// policy itself. frame-ancestors is dropped: browsers ignore it in a meta tag.
const metaCsp = csp.replace("https://api.serversnag.com", apiOrigin).replace(/\s*frame-ancestors [^;]+;?/, "");
// The sitemap's origin, as in public/robots.txt: a self-hosted copy edits both.
const siteOrigin = "https://serversnag.com";

export default defineConfig({
  preview: { headers: { "Content-Security-Policy": csp.replace("https://api.serversnag.com", apiOrigin) } },
  plugins: [
    vue({ template: { compilerOptions: { isCustomElement: (tag) => tag === "altcha-widget" } } }),
    compression({ algorithms: ["brotliCompress"], exclude: [/\.(br)$/, /\.(gz)$/], threshold: 1024 }),
    {
      name: "csp-meta",
      // Build only: the dev server talks to an API origin the policy does not list.
      apply: "build",
      transformIndexHtml: () => [
        { tag: "meta", attrs: { "http-equiv": "Content-Security-Policy", content: metaCsp }, injectTo: "head-prepend" },
      ],
    },
  ],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
      "~": fileURLToPath(new URL(".", import.meta.url)),
    },
  },
  css: { transformer: "lightningcss" },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    cssMinify: "lightningcss",
    assetsInlineLimit: 4096,
    chunkSizeWarningLimit: 1000,
    rollupOptions: {
      output: {
        manualChunks(id: string) {
          // ALTCHA (alert form only) and PostHog (production only) stay in lazy chunks.
          if (id.includes("node_modules") && !id.includes("/altcha/") && !id.includes("/posthog-js/")) return "vendor";
        },
      },
    },
  },
  ssgOptions: {
    dirStyle: "nested",
    formatting: "none",
    // One pre-rendered page per server type, from the committed snapshot.
    includedRoutes(paths: string[]) {
      const flat = paths.filter((p) => !p.includes(":"));
      return [...flat, ...serverTypes.map((t) => `/types/${t.name}/`), "/404"];
    },
    // GitHub Pages serves 404.html, with a 404 status, for unknown paths.
    onFinished() {
      renameSync("dist/404/index.html", "dist/404.html");
      rmSync("dist/404", { recursive: true });
      // vite-ssg's SSR manifest lists source paths; the upload keeps dot directories, so drop it.
      rmSync("dist/.vite", { recursive: true, force: true });
      // Indexable pages only: manage, confirm and unsubscribe are noindex.
      const pages = ["/", "/ovh/", "/privacy/", "/terms/", "/docs/mcp/", ...serverTypes.map((t) => `/types/${t.name}/`)];
      const urls = pages.map((p) => `  <url><loc>${siteOrigin}${p}</loc></url>`).join("\n");
      writeFileSync(
        "dist/sitemap.xml",
        `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls}\n</urlset>\n`,
      );
    },
  },
  server: { port: 5173 },
  test: { environment: "node", include: ["src/**/*.test.ts"] },
});
