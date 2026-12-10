// Fails the build when a pre-rendered page is missing or would break the CSP.
import { createHash } from "node:crypto";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import serverTypes from "../shared/server-types.json" with { type: "json" };

const dist = "dist";
const problems: string[] = [];
const read = (path: string) => (existsSync(join(dist, path)) ? readFileSync(join(dist, path), "utf8") : null);

// .well-known/ ships only because the Pages upload keeps dot directories.
const required = ["index.html", "ovh/index.html", "privacy/index.html", "terms/index.html", "docs/mcp/index.html", "404.html", "_headers", "sw.js", "manifest.webmanifest",
  "robots.txt", "sitemap.xml", "llms.txt", ".well-known/ai-catalog.json", ".well-known/agent-skills/index.json"];
for (const file of required) {
  if (read(file) === null) problems.push(`missing dist/${file}`);
}
for (const { name } of serverTypes) {
  const html = read(`types/${name}/index.html`);
  const title = `<title>Hetzner ${name.toUpperCase()} availability: alerts in seconds | ServerSnag</title>`;
  if (html === null) problems.push(`missing dist/types/${name}/index.html`);
  else if (!html.includes(title)) problems.push(`dist/types/${name}/index.html lacks its title`);
}

// index.html ships Hetzner's description; the OVHcloud page must override it, not inherit "within seconds".
const ovh = read("ovh/index.html") ?? "";
if (ovh) {
  if (!ovh.includes("<title>OVHcloud Kimsufi, So you Start and Rise availability alerts | ServerSnag</title>")) problems.push("dist/ovh/index.html lacks its title");
  if (/within seconds/i.test(ovh)) problems.push('dist/ovh/index.html contains "within seconds"');
}

// The docs page carries its text in the HTML: title, address and every tool.
const docs = read("docs/mcp/index.html") ?? "";
for (const need of ["<title>Connect an AI assistant (MCP) | ServerSnag</title>", "https://mcp.serversnag.com/mcp",
  "get_availability", "get_server_type", "list_providers", "prepare_alert", "claude mcp add", "Copy address", ".cursor/mcp.json"]) {
  if (!docs.includes(need)) problems.push(`dist/docs/mcp/index.html lacks ${need}`);
}

// The upload keeps dot entries: only .well-known/ may ship.
for (const e of readdirSync(dist)) if (e.startsWith(".") && e !== ".well-known") problems.push(`dist/${e} would ship`);

// The sitemap lists every indexable page and none of the noindex ones.
const sitemap = read("sitemap.xml") ?? "";
for (const path of ["/", "/ovh/", "/privacy/", "/terms/", "/docs/mcp/", ...serverTypes.map((t) => `/types/${t.name}/`)]) {
  if (!sitemap.includes(`<loc>https://serversnag.com${path}</loc>`)) problems.push(`sitemap.xml lacks ${path}`);
}
for (const path of ["/manage/", "/confirm/", "/unsubscribe/", "/404"]) {
  if (sitemap.includes(path)) problems.push(`sitemap.xml lists noindex ${path}`);
}

// Agents check each skill against its digest; registries read the catalog's entries.
const origin = "https://serversnag.com";
const local = (url: string) => (url.startsWith(origin) ? read(url.slice(origin.length + 1)) : null);
for (const skill of JSON.parse(read(".well-known/agent-skills/index.json") ?? '{"skills":[]}').skills) {
  const body = local(skill.url);
  const digest = body === null ? "" : `sha256:${createHash("sha256").update(body).digest("hex")}`;
  if (skill.digest !== digest) problems.push(`agent skill ${skill.name}: digest does not match ${skill.url}`);
}
for (const e of JSON.parse(read(".well-known/ai-catalog.json") ?? '{"entries":[]}').entries) {
  if (!/^urn:air:serversnag\.com:[a-z-]+:[a-z-]+$/.test(e.identifier)) problems.push(`ai-catalog: bad identifier ${e.identifier}`);
  if ("url" in e === "data" in e) problems.push(`ai-catalog ${e.identifier}: needs exactly one of url or data`);
  if (e.url?.startsWith(origin) && local(e.url) === null) problems.push(`ai-catalog ${e.identifier}: ${e.url} is not in dist`);
}

// script-src has no 'unsafe-inline': no inline scripts, no inline handlers.
function* htmlFiles(dir: string): Generator<string> {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = join(dir, e.name);
    if (e.isDirectory()) yield* htmlFiles(p);
    else if (e.name.endsWith(".html")) yield p;
  }
}
for (const file of htmlFiles(dist)) {
  const html = readFileSync(file, "utf8");
  // The policy travels in the page: the host cannot send response headers.
  const metas = html.match(/<meta http-equiv="Content-Security-Policy"[^>]*>/g) ?? [];
  const firstScript = html.search(/<script/i);
  if (metas.length !== 1) problems.push(`${file}: ${metas.length} CSP meta tags, want 1`);
  else {
    const meta = metas[0];
    if (firstScript !== -1 && html.indexOf(meta) > firstScript) problems.push(`${file}: CSP meta after a <script>`);
    for (const need of ["script-src 'self'", "connect-src 'self'"]) if (!meta.includes(need)) problems.push(`${file}: CSP meta lacks ${need}`);
    // Browsers ignore frame-ancestors in a meta tag and log an error.
    if (meta.includes("frame-ancestors")) problems.push(`${file}: CSP meta carries frame-ancestors`);
  }
  if (/<script(?![^>]*\bsrc=)[^>]*>/i.test(html)) problems.push(`${file}: inline <script>`);
  if (/<[^>]+\son[a-z]+=/i.test(html)) problems.push(`${file}: inline event handler`);
}

if (problems.length) {
  console.error(problems.join("\n"));
  process.exit(1);
}
console.log(`prerender ok: ${serverTypes.length} type pages`);
