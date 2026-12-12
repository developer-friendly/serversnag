/// <reference types="vitest/config" />
import { appendFileSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";
import vue from "@vitejs/plugin-vue";
import { defineConfig, loadEnv } from "vite";
import compression from "vite-plugin-compression2";
import serverTypes from "./shared/server-types.json" with { type: "json" };

// Who runs the site and where is the build's environment (VITE_*, README):
// nothing here names an operator or an origin.
const env = loadEnv(process.env.NODE_ENV ?? "production", process.cwd(), "VITE_");
// The sitemap's origin. Empty: a build that does not know where it is served
// ships no sitemap and none of the files that describe one site.
const siteOrigin = (env.VITE_SITE_URL ?? "").replace(/\/$/, "");
// The policy in public/_headers allows the page's own origin only. An API or
// an analytics host on another origin is added here.
const headers = readFileSync("public/_headers", "utf8");
const connect = [env.VITE_API_BASE_URL, env.VITE_POSTHOG_HOST].filter(Boolean).map((u) => new URL(u).origin);
const csp = (headers.match(/Content-Security-Policy: (.+)/)?.[1] ?? "").replace("connect-src 'self'", ["connect-src 'self'", ...connect].join(" "));
// The static host sends no response headers, so every built page carries the
// policy itself. frame-ancestors is dropped: browsers ignore it in a meta tag.
const metaCsp = csp.replace(/\s*frame-ancestors [^;]+;?/, "");

export default defineConfig({
  // `vite preview` serves the production policy, so the browser e2e exercises it.
  preview: { headers: { "Content-Security-Policy": csp } },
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
      writeFileSync("dist/_headers", headers.replace(/Content-Security-Policy: .+/, `Content-Security-Policy: ${csp}`));
      if (!siteOrigin) {
        // These name one site's addresses; without an origin they would name someone else's.
        rmSync("dist/llms.txt", { force: true });
        rmSync("dist/.well-known", { recursive: true, force: true });
        return;
      }
      // Indexable pages only: manage, confirm and unsubscribe are noindex.
      const pages = [
        "/",
        "/ovh/",
        ...(env.VITE_LEGAL_NAME ? ["/privacy/", "/terms/"] : []),
        ...(env.VITE_MCP_URL ? ["/docs/mcp/"] : []),
        ...serverTypes.map((t) => `/types/${t.name}/`),
      ];
      const urls = pages.map((p) => `  <url><loc>${siteOrigin}${p}</loc></url>`).join("\n");
      writeFileSync(
        "dist/sitemap.xml",
        `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls}\n</urlset>\n`,
      );
      appendFileSync("dist/robots.txt", `\nSitemap: ${siteOrigin}/sitemap.xml\n`);
    },
  },
  server: { port: 5173 },
  test: { environment: "node", include: ["src/**/*.test.ts"] },
});
