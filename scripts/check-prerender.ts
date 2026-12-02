// Fails the build when a pre-rendered page is missing or would break the CSP.
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import serverTypes from "../shared/server-types.json" with { type: "json" };

const dist = "dist";
const problems: string[] = [];
const read = (path: string) => (existsSync(join(dist, path)) ? readFileSync(join(dist, path), "utf8") : null);

for (const file of ["index.html", "privacy/index.html", "404.html", "_headers", "sw.js", "manifest.webmanifest"]) {
  if (read(file) === null) problems.push(`missing dist/${file}`);
}
for (const { name } of serverTypes) {
  const html = read(`types/${name}/index.html`);
  const title = `<title>Hetzner ${name.toUpperCase()} availability: alerts in seconds | ServerSnag</title>`;
  if (html === null) problems.push(`missing dist/types/${name}/index.html`);
  else if (!html.includes(title)) problems.push(`dist/types/${name}/index.html lacks its title`);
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
