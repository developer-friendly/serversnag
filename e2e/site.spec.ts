// The whole product in a real browser, against the real API: run e2e/run.sh.
import { createHmac } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer, type Server } from "node:https";
import { expect, test, type Page } from "@playwright/test";

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set: run e2e/run.sh`);
  return v;
}

const fakeHetzner = env("E2E_FAKE_HETZNER_URL");
const fakeOVH = env("E2E_FAKE_OVH_URL");
const mailpit = env("E2E_MAILPIT_URL");
const hookPort = Number(env("E2E_HOOK_PORT"));
const hookURL = `https://localhost:${hookPort}/hook`;

interface Hook {
  event: string;
  signature: string;
  body: string;
}
const hooks: Hook[] = [];
let receiver: Server;

// Shared across the serial steps below.
let manageURL = "";
let secret = "";
let emailAddress = "";

const signedWith = (h: Hook, key: string) => h.signature === "sha256=" + createHmac("sha256", key).update(h.body).digest("hex");
const signed = (h: Hook) => signedWith(h, secret);

test.describe.configure({ mode: "serial" });

test.beforeAll(async () => {
  receiver = createServer({ cert: readFileSync(env("E2E_HOOK_CERT")), key: readFileSync(env("E2E_HOOK_KEY")) }, (req, res) => {
    let body = "";
    req.on("data", (c: Buffer) => (body += c.toString()));
    req.on("end", () => {
      hooks.push({ event: String(req.headers["x-serversnag-event"]), signature: String(req.headers["x-serversnag-signature"]), body });
      res.writeHead(204).end();
    });
  });
  await new Promise<void>((resolve) => receiver.listen(hookPort, "127.0.0.1", resolve));
});

test.afterAll(async () => {
  await new Promise<void>((resolve) => receiver.close(() => resolve()));
});

// Any CSP violation or uncaught error fails the step it happened in.
let problems: string[] = [];
test.beforeEach(({ page }) => {
  problems = [];
  page.on("console", (m) => {
    if (m.type() === "error" || /Content Security Policy|Refused to/i.test(m.text())) problems.push(m.text());
  });
  page.on("pageerror", (e) => problems.push(e.message));
});
test.afterEach(() => {
  expect(problems, "console errors or CSP violations").toEqual([]);
});

async function live(page: Page) {
  await expect(page.getByText("Reconnecting to live updates")).toHaveCount(0);
}

test("the board renders live with a sold-out cell", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("status").first()).toContainText("orderable");
  await expect(page.getByRole("button", { name: "CAX21 sold out in Falkenstein, never seen orderable: get an alert" })).toBeVisible();
  await live(page);
  // Arm64 leads the board.
  await expect(page.locator("tbody th[scope=row] .type").first()).toHaveText("CAX11");
  // Priced like every provider's board: one price per row, "from" where locations differ.
  const table = page.getByRole("region", { name: "Availability by server type and location" });
  await expect(table.getByRole("columnheader", { name: "Per month" })).toBeVisible();
  await expect(table.getByRole("row", { name: /CAX21/ })).toContainText("€10.49");
  await expect(table.getByRole("row", { name: /CPX22/ })).toContainText("from €16.49");
});

const setupLink = (d: unknown) => "/#setup=" + Buffer.from(JSON.stringify(d)).toString("base64url");
const draftOf = (target: string) => ({ v: 1, channel: "webhook", target, watches: [{ server_type: "cax21", location: "fsn1", provider: "hetzner" }] });

test("an agent's setup link pre-fills the form and clears the fragment", async ({ page }) => {
  const target = "https://hooks.example.com/h";
  let posts = 0;
  await page.route("**/subscriptions", (route) => {
    if (route.request().method() === "POST") posts++;
    return route.continue();
  });
  await page.goto(setupLink(draftOf(target)));

  await expect(page.locator(".draft-card")).toContainText("A link prepared this alert. Alerts will go to:");
  await expect(page.locator(".draft-card code")).toHaveText(`Webhook: ${target}`);
  await expect(page.getByRole("list", { name: "Watching" })).toContainText("CAX21 · Falkenstein");
  await expect(page.getByRole("radio", { name: "Webhook" })).toBeChecked();
  await expect(page.getByLabel("Your HTTPS endpoint")).toHaveValue(target);
  await expect(page).not.toHaveURL(/#setup/);
  expect(posts).toBe(0);

  await page.reload();
  await expect(page.locator(".draft-card")).toHaveCount(0);
  await expect(page.getByLabel("Your HTTPS endpoint")).toHaveCount(0);
});

test("a setup link cannot inject markup", async ({ page }) => {
  await page.goto(setupLink(draftOf("https://example.com/h?x=<img src=x onerror=window.__pwned=1>")));
  await expect(page.locator(".draft-card code")).toContainText("<img");
  await expect(page.locator("img[src='x']")).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { __pwned?: unknown }).__pwned)).toBeUndefined();
});

test("a broken setup link shows a gentle notice", async ({ page }) => {
  await page.goto("/#setup=%%%");
  await expect(page.getByText("That setup link couldn't be used, so the form is empty. Pick what to watch below.")).toBeVisible();
  await expect(page).not.toHaveURL(/#setup/);
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await expect(page.getByRole("list", { name: "Watching" })).toBeVisible();
});

// Session history must not keep a secret fragment: Back would put it in the
// address bar again and re-apply it.
async function leaveAndComeBack(page: Page, secret: string): Promise<string[]> {
  await expect(page).not.toHaveURL(new RegExp(secret));
  const urls: string[] = [];
  page.on("framenavigated", (f) => {
    if (f === page.mainFrame()) urls.push(f.url());
  });
  const state = () => page.evaluate(() => JSON.stringify(history.state));
  expect(await state()).not.toContain(secret);
  await page.locator("footer").getByRole("link", { name: "Privacy" }).click();
  await expect(page).toHaveURL(/\/privacy\/$/);
  expect(await state()).not.toContain(secret);
  await page.goBack();
  await expect(page).not.toHaveURL(/\/privacy\/$/);
  expect(await state()).not.toContain(secret);
  return urls;
}

test("Back after a setup link brings back neither the link nor the draft", async ({ page }) => {
  await page.goto(setupLink(draftOf("https://hooks.example.com/h")));
  await expect(page.locator(".draft-card")).toBeVisible();
  const urls = await leaveAndComeBack(page, "#setup=");
  // The form is back with its channels loaded: a re-applied draft would show by now.
  await expect(page.getByRole("radio", { name: "Webhook" })).toBeVisible();
  await expect(page.locator(".draft-card")).toHaveCount(0);
  expect(urls.length).toBeGreaterThan(0);
  expect(urls.filter((u) => u.includes("#setup="))).toEqual([]);
});

// Neither page calls the API before its button is pressed, so a made-up token will do.
for (const [path, button] of [
  ["/confirm/", "Confirm alerts"],
  ["/unsubscribe/", "Stop alerts"],
]) {
  test(`Back after a token link to ${path} does not bring the token back`, async ({ page }) => {
    await page.goto(path + "#t=e2e-not-a-real-token");
    await expect(page.getByRole("button", { name: button })).toBeVisible();
    const urls = await leaveAndComeBack(page, "#t=");
    await expect(page.getByText(/^This link is incomplete\./)).toBeVisible();
    expect(urls.length).toBeGreaterThan(0);
    expect(urls.filter((u) => u.includes("#t="))).toEqual([]);
  });
}

test("setting up alerts by webhook shows the manage link and the secret once", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: /CAX21 sold out in Falkenstein/ }).click();
  await expect(page).toHaveURL(/type=cax21&location=fsn1#get-alerts/);
  await expect(page.getByRole("list", { name: "Watching" })).toContainText("CAX21 · Falkenstein");

  await page.getByText("Webhook", { exact: true }).click();
  await page.getByLabel("Your HTTPS endpoint").fill(hookURL);
  await page.getByRole("button", { name: "Turn on alerts" }).click();

  await expect(page.getByText("You're set. Save this link to change or stop your alerts:")).toBeVisible({ timeout: 20_000 });
  await expect(page.getByText("Your signing secret. We show it once:")).toBeVisible();
  manageURL = (await page.locator(".linkbox code").textContent()) ?? "";
  secret = (await page.locator("code.secret").textContent()) ?? "";
  expect(manageURL).toMatch(/\/manage\/#t=/);
  expect(secret).toMatch(/^[0-9a-f]{64}$/);

  // The setup's test delivery is signed with that secret.
  const test = hooks.find((h) => h.event === "test");
  expect(test && signed(test)).toBe(true);
});

test("setting up alerts by email confirms only on click", async ({ page, request }) => {
  const address = (emailAddress = `e2e-${Date.now()}@example.test`);
  await page.goto("/types/cax21/");
  await expect(page).toHaveTitle("Hetzner CAX21 availability: alerts in seconds | ServerSnag");
  await expect(page.getByRole("list", { name: "Watching" })).toContainText("CAX21 · any location");

  await page.getByText("Email", { exact: true }).click();
  await page.getByLabel("Email address").fill(address);
  await page.getByRole("button", { name: "Turn on alerts" }).click();
  await expect(page.getByText("Check your inbox. The link works for 24 hours.")).toBeVisible({ timeout: 20_000 });

  let link = "";
  await expect(async () => {
    const found = await (await request.get(`${mailpit}/api/v1/search?query=${encodeURIComponent(`to:${address}`)}`)).json();
    const id = found.messages?.[0]?.ID;
    expect(id).toBeTruthy();
    const msg = await (await request.get(`${mailpit}/api/v1/message/${id}`)).json();
    link = String(msg.Text).match(/http:\/\/localhost:\d+\/confirm\/#t=[\w.-]+/)?.[0] ?? "";
    expect(link).not.toBe("");
  }).toPass({ timeout: 15_000 });

  const confirmCalls: string[] = [];
  page.on("request", (r) => {
    if (r.url().includes("/subscriptions/confirm")) confirmCalls.push(r.url());
  });
  await page.goto(link);
  await expect(page.getByRole("button", { name: "Confirm alerts" })).toBeVisible();
  await page.waitForTimeout(1_000);
  expect(confirmCalls, "the API was called before the click").toHaveLength(0);
  await expect(page).not.toHaveURL(/#t=/);

  await page.getByRole("button", { name: "Confirm alerts" }).click();
  await expect(page.getByText("You're set. Save this link to change or stop your alerts:")).toBeVisible();
  expect(confirmCalls).toHaveLength(1);
});

test("a comeback turns the cell live and reaches the webhook, signed", async ({ page, request }) => {
  await page.goto("/");
  await live(page);
  await page.evaluate(() => ((window as unknown as { marker: number }).marker = 1));
  const before = hooks.length;

  expect((await request.post(`${fakeHetzner}/flip?pair=cax21@fsn1`)).ok()).toBe(true);

  const cell = page.getByRole("button", { name: "CAX21 orderable in Falkenstein: create it" });
  await expect(cell).toBeVisible();
  expect(await page.evaluate(() => (window as unknown as { marker?: number }).marker), "the page reloaded").toBe(1);

  await expect(() => {
    const alert = hooks.slice(before).find((h) => h.event === "availability.available");
    expect(alert).toBeTruthy();
    expect(signed(alert as Hook)).toBe(true);
    expect(JSON.parse((alert as Hook).body)).toMatchObject({ server_type: "cax21", location: "fsn1" });
  }).toPass({ timeout: 10_000 });

  await cell.click();
  const panel = page.getByRole("dialog", { name: "CAX21 in Falkenstein" });
  await expect(panel).toContainText("Hetzner reports CAX21 orderable in Falkenstein at €10.49/mo. Create it soon");
  await expect(panel).toContainText("Plan cax21. The price excludes VAT.");
  await expect(page.getByRole("link", { name: "Create in Hetzner Console" })).toHaveAttribute(
    "href",
    "https://console.hetzner.com/create/server?type=cax21&location=fsn1",
  );
  await page.getByRole("button", { name: "Close" }).click();
});

test("an alert email's unsubscribe link works in a browser", async ({ page, request }) => {
  // Mail clients without one-click POST open List-Unsubscribe with a GET.
  let unsubscribeURL = "";
  await expect(async () => {
    const q = encodeURIComponent(`to:${emailAddress} subject:available`);
    const found = await (await request.get(`${mailpit}/api/v1/search?query=${q}`)).json();
    const id = found.messages?.[0]?.ID;
    expect(id).toBeTruthy();
    const headers = await (await request.get(`${mailpit}/api/v1/message/${id}/headers`)).json();
    unsubscribeURL = String(headers["List-Unsubscribe"]?.[0] ?? "").replace(/^<|>$/g, "");
    expect(unsubscribeURL).toContain("/api/v1/unsubscribe?t=");
  }).toPass({ timeout: 15_000 });

  const posts: string[] = [];
  page.on("request", (r) => {
    if (r.method() === "POST" && r.url().includes("/unsubscribe")) posts.push(r.url());
  });
  await page.goto(unsubscribeURL);
  await expect(page).toHaveURL(/\/unsubscribe\/$/);
  await expect(page.getByRole("button", { name: "Stop alerts" })).toBeVisible();
  expect(posts, "unsubscribed before the click").toHaveLength(0);
  await page.getByRole("button", { name: "Stop alerts" }).click();
  await expect(page.getByText("Done. You won't get any more alerts from ServerSnag.")).toBeVisible();
  expect(posts).toHaveLength(1);
});

test("the manage page tests, pauses, edits and deletes", async ({ page }) => {
  await page.goto(manageURL);
  await expect(page.getByText(/^Alerts on, going to localhost/)).toBeVisible();
  await expect(page).not.toHaveURL(/#t=/);

  const before = hooks.length;
  await page.getByRole("button", { name: "Send a test alert" }).click();
  await expect(page.getByText("Test alert sent. It should arrive within seconds.")).toBeVisible();
  await expect(() => expect(hooks.slice(before).some((h) => h.event === "test" && signed(h))).toBe(true)).toPass();

  await page.getByRole("button", { name: "Pause" }).click();
  await expect(page.getByText(/^Paused\./)).toBeVisible();
  await page.getByRole("button", { name: "Resume" }).click();
  await expect(page.getByText(/^Alerts on/)).toBeVisible();

  await page.getByLabel("Server type").selectOption("cax11");
  await page.getByRole("button", { name: "Add" }).click();
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page.getByText("Saved.")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("list", { name: "Watching" })).toContainText("CAX11 · any location");

  page.once("dialog", (d) => void d.accept());
  await page.getByRole("button", { name: "Stop all alerts" }).click();
  await expect(page.getByText("Done. You won't get any more alerts from ServerSnag.")).toBeVisible();
});

test("the footer and the alert form link the terms", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("#get-alerts").getByRole("link", { name: "terms" })).toHaveAttribute("href", "/terms/");
  await page.locator("footer").getByRole("link", { name: "Terms" }).click();
  await expect(page.getByRole("heading", { name: "Terms", exact: true })).toBeVisible();
  await expect(page.getByText("not affiliated with, endorsed by or sponsored by")).toBeVisible();
});

test("the navbar links the docs and marks no page it does not list", async ({ page }) => {
  await page.goto("/");
  const nav = page.getByRole("navigation", { name: "Site" });
  await expect(nav.getByRole("link")).toHaveText(["Docs", "Source"]);
  await expect(nav.locator('[aria-current="page"]')).toHaveCount(0);
  await expect(nav.getByRole("link", { name: "Source" })).toHaveAttribute("href", "https://github.com/developer-friendly/serversnag");
  const footer = page.getByRole("contentinfo");
  await expect(footer.getByRole("link")).toHaveText(["Docs", "Privacy", "Terms", "Source", "Sponsor"]);
  await expect(footer.getByRole("link", { name: "Sponsor" })).toHaveAttribute("href", "https://github.com/sponsors/meysam81");
  await page.setViewportSize({ width: 360, height: 740 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test("the navbar fits a 320px screen on one row", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto("/");
  const logo = await page.getByRole("link", { name: "ServerSnag" }).first().boundingBox();
  const docs = await page.getByRole("navigation", { name: "Site" }).getByRole("link", { name: "Docs" }).boundingBox();
  expect(Math.abs((logo!.y + logo!.height / 2) - (docs!.y + docs!.height / 2))).toBeLessThan(8);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320);
});

test("the docs page explains the MCP server and is the current nav item", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("navigation", { name: "Site" }).getByRole("link", { name: "Docs" }).click();
  await expect(page).toHaveURL(/\/docs\/mcp\/$/);
  await expect(page.getByRole("heading", { level: 1, name: "Connect an AI assistant" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Site" }).getByRole("link", { name: "Docs" })).toHaveAttribute("aria-current", "page");
  await expect(page.getByText("https://mcp.serversnag.com/mcp").first()).toBeVisible();
  await expect(page.getByRole("button", { name: "Copy address" })).toBeVisible();
  await expect(page.getByRole("rowheader")).toHaveText(["get_availability", "get_server_type", "list_providers", "prepare_alert"]);
});

test("unknown pages say so", async ({ page }) => {
  await page.goto("/nope/");
  await expect(page.getByRole("heading", { name: "Page not found" })).toBeVisible();
});

// OVHcloud: the API also tracks a fake OVHcloud (e2e/run.sh) serving the
// adapter's fixture. KS-1 is in stock in Gravelines, sold out in London and
// delivered later in Beauharnois; So you Start's only server is orderable
// nowhere. The alert set up below is OVHcloud's own, apart from the Hetzner one
// above.
let ovhManageURL = "";
let ovhSecret = "";

// A response page.route fulfils in the API's place needs the CORS header, or
// the browser reports a network error instead of its status.
const cors = { "access-control-allow-origin": "*" };
const ks1London = "/restock?plan=24sk102&storage=softraid-2x2000sa&dc=lon";

// The watches the page sends with method to path, read by intercepting the
// request: without a route, Playwright does not see the body ky sends.
async function sentWatches(page: Page, method: string, path: RegExp): Promise<() => unknown> {
  let watches: unknown;
  await page.route(path, (route) => {
    if (route.request().method() === method) watches = route.request().postDataJSON().watches;
    return route.continue();
  });
  return () => watches;
}

test("the provider bar switches provider without a reload", async ({ page }) => {
  const bar = page.getByRole("navigation", { name: "Providers" });
  const hetzner = bar.getByRole("link", { name: "Hetzner Cloud", exact: true });
  const ovh = bar.getByRole("link", { name: "OVHcloud", exact: true });

  await page.goto("/types/cax21/");
  await expect(hetzner).toHaveAttribute("aria-current", "page");

  await page.goto("/");
  await expect(bar.getByRole("link")).toHaveText(["Hetzner Cloud", "OVHcloud"]);
  await expect(hetzner).toHaveAttribute("aria-current", "page");
  await expect(ovh).not.toHaveAttribute("aria-current");
  const names = page.locator("tbody th[scope=row] .type");
  await expect(names.first()).toHaveText("CAX11");
  await page.evaluate(() => ((window as unknown as { marker: number }).marker = 1));

  await ovh.click();
  await expect(page).toHaveURL(/\/ovh\/$/);
  await expect(ovh).toHaveAttribute("aria-current", "page");
  await expect(hetzner).not.toHaveAttribute("aria-current");
  await expect(page.getByRole("heading", { name: "Kimsufi", exact: true })).toBeVisible();
  await expect(names.filter({ hasText: "CAX11" })).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { marker?: number }).marker), "the page reloaded").toBe(1);
});

test("the OVHcloud page draws its groups", async ({ page }) => {
  await page.goto("/ovh/");
  await expect(page).toHaveTitle("OVHcloud Kimsufi, So you Start and Rise availability alerts | ServerSnag");
  await expect(page.locator('meta[name="description"]')).toHaveAttribute(
    "content",
    "Live OVHcloud Kimsufi, So you Start and Rise availability for every server and datacenter. Get an alert when a sold-out server is orderable again. Free, no account.",
  );
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("OVHcloud dedicated server availability, live");
  await expect(page.getByRole("heading", { level: 2, name: "Every server, every datacenter" })).toBeVisible();

  const kimsufi = page.getByRole("heading", { level: 3, name: "Kimsufi", exact: true });
  await expect(kimsufi).toBeVisible();
  await expect(kimsufi.locator("..")).toContainText(/\d+ servers? · \d+ orderable/);
  const table = page.getByRole("region", { name: "Kimsufi availability by server and datacenter" });
  await expect(table.getByRole("columnheader", { name: "Per month" })).toBeVisible();
  await expect(table.locator("tbody th[scope=row] .type")).toHaveText(["KS-1"]);
  await expect(table.getByRole("row", { name: /KS-1/ })).toContainText("€20.90");
  // OVHcloud's servers have no page of their own.
  await expect(table.getByRole("link")).toHaveCount(0);
  await expect(page.locator('a[href^="/types/"]')).toHaveCount(0);

  // KS-1 alone holds every state the fixture has.
  for (const name of [
    "KS-1 orderable in Gravelines: order it",
    "KS-1 orderable in Roubaix, delivery 24h: order it",
    "KS-1 orderable in Strasbourg, few left: order it",
    "KS-1 not in stock in Beauharnois, delivered in about 72h: order or get an alert",
    "KS-1 sold out in London, never seen orderable: get an alert",
    "KS-1 in Frankfurt, OVHcloud does not say: get an alert",
    "KS-1 in Warsaw, OVHcloud does not say: get an alert",
  ]) {
    await expect(table.getByRole("button", { name, exact: true })).toBeVisible();
  }

  const legend = page.locator(".legend");
  await expect(legend).toContainText("few left");
  await expect(legend).toContainText("delivered later");
  await expect(legend).toContainText("OVHcloud doesn't say");
  await expect(legend).not.toContainText("sold out");

  await expect(page.locator("#get-alerts")).toContainText("An alert means OVHcloud reports the advertised configuration deliverable within 24 hours.");
  await expect(page.locator("body")).not.toContainText("within seconds");
});

test("the OVHcloud board's chips and Orderable only filter its rows", async ({ page }) => {
  await page.goto("/ovh/");
  const names = page.locator("tbody th[scope=row] .type");
  const chip = (name: string) => page.getByRole("group", { name: "Range" }).getByRole("button", { name, exact: true });
  const orderableOnly = page.getByRole("checkbox", { name: "Orderable only" });
  await expect(names).toHaveText(["KS-1", "SYS-5", "RISE-STOR", "RISE-8"]);
  await expect(chip("All 4")).toHaveAttribute("aria-pressed", "true");

  await chip("Rise 2").click();
  await expect(chip("Rise 2")).toHaveAttribute("aria-pressed", "true");
  await expect(chip("All 4")).toHaveAttribute("aria-pressed", "false");
  await expect(names).toHaveText(["RISE-STOR", "RISE-8"]);
  await expect(page.getByRole("heading", { name: "Kimsufi", exact: true })).toHaveCount(0);

  await chip("All 4").click();
  await expect(names).toHaveText(["KS-1", "SYS-5", "RISE-STOR", "RISE-8"]);

  // SYS-5 is orderable nowhere: its row goes, and with it So you Start's table.
  await orderableOnly.check();
  await expect(names).toHaveText(["KS-1", "RISE-STOR", "RISE-8"]);
  await expect(page.getByRole("heading", { name: "So you Start", exact: true })).toHaveCount(0);
  await chip("So you Start 1").click();
  await expect(page.getByRole("status").filter({ hasText: "Nothing here is orderable right now. Pick a sold-out cell to get an alert." })).toBeVisible();
  await expect(page.locator("table")).toHaveCount(0);

  await orderableOnly.uncheck();
  await expect(names).toHaveText(["SYS-5"]);
});

test("the OVHcloud alert form lists OVHcloud's servers", async ({ page }) => {
  await page.goto("/ovh/");
  const form = page.locator("#get-alerts");
  const server = form.getByRole("combobox", { name: "Server", exact: true });
  const datacenter = form.getByRole("combobox", { name: "Datacenter", exact: true });
  await expect(server).toBeEnabled();
  await expect(server.locator("optgroup")).toHaveCount(3);
  await expect(server.locator('optgroup[label="Kimsufi"] option')).toHaveText(["KS-1"]);
  await expect(server.locator('optgroup[label="Rise"] option')).toHaveText(["RISE-STOR", "RISE-8"]);
  await expect(datacenter.locator("option").first()).toHaveText("Any datacenter");

  await server.selectOption({ label: "KS-1" });
  await datacenter.selectOption({ label: "London (lon)" });
  await form.getByRole("button", { name: "Add", exact: true }).click();
  await expect(form.getByRole("list", { name: "Watching" }).getByRole("listitem")).toHaveText([/^KS-1 · London/]);
});

test("a server sold under two plan codes is watched under both", async ({ page }) => {
  // The fake OVHcloud sells KS-1 under one plan code. The board as the API would send it
  // if KS-1 had a second, 24sk102-sgp, sold out in a datacenter the row had no cell in yet.
  const folded = async (url: string) => {
    const board = await (await page.request.get(url)).json();
    const group = board.groups.find((g: { rows: { name: string }[] }) => g.rows.some((r) => r.name === "KS-1"));
    group.rows.find((r: { name: string }) => r.name === "KS-1").server_types.push("24sk102-sgp");
    group.locations.push("sgp");
    board.locations.push({ name: "sgp", city: "Singapore", country: "SG" });
    board.server_types.push({ ...board.server_types.find((t: { name: string }) => t.name === "24sk102"), name: "24sk102-sgp" });
    const ks1 = board.cells.find((c: { server_type: string }) => c.server_type === "24sk102");
    board.cells.push({
      server_type: "24sk102-sgp",
      location: "sgp",
      available: false,
      state: "sold_out",
      changed_at: board.checked_at,
      last_available_at: null,
      price_monthly: ks1.price_monthly,
      provider: "ovh",
      order_url: ks1.order_url,
    });
    return board;
  };
  await page.route(/\/api\/v1\/availability\?provider=ovh$/, async (route) => route.fulfill({ headers: cors, json: await folded(route.request().url()) }));
  await page.route(/\/api\/v1\/availability\/stream\?provider=ovh$/, async (route) => {
    const board = await folded(route.request().url().replace("/availability/stream", "/availability"));
    await route.fulfill({ headers: cors, contentType: "text/event-stream", body: `event: snapshot\ndata: ${JSON.stringify(board)}\n\n` });
  });
  // The alert is not sent: the API knows no 24sk102-sgp. A plausible answer lets the form finish.
  let sent: unknown;
  await page.route(/\/api\/v1\/subscriptions$/, (route) => {
    if (route.request().method() !== "POST") return route.continue();
    sent = route.request().postDataJSON().watches;
    return route.fulfill({
      status: 201,
      headers: cors,
      json: { id: "e2e", status: "active", next: { kind: "done", url: "" }, manage_url: "http://localhost/manage/#t=e2e", webhook_secret: "" },
    });
  });

  await page.goto("/ovh/");
  const form = page.locator("#get-alerts");
  const datacenter = form.getByRole("combobox", { name: "Datacenter", exact: true });
  await form.getByRole("combobox", { name: "Server", exact: true }).selectOption({ label: "KS-1" });
  await expect(datacenter.locator("option", { hasText: "Singapore (sgp)" })).toHaveCount(1);
  await datacenter.selectOption({ label: "Any datacenter" });
  await form.getByRole("button", { name: "Add", exact: true }).click();

  const chips = form.getByRole("list", { name: "Watching" }).getByRole("listitem");
  await expect(chips).toHaveText([/^KS-1 · any datacenter · 24sk102\s*×$/, /^KS-1 · any datacenter · 24sk102-sgp\s*×$/]);
  await expect(chips.nth(0).getByRole("button")).toHaveAccessibleName("Stop watching KS-1 (24sk102) in any datacenter");
  await expect(chips.nth(1).getByRole("button")).toHaveAccessibleName("Stop watching KS-1 (24sk102-sgp) in any datacenter");

  await page.getByText("Webhook", { exact: true }).click();
  await page.getByLabel("Your HTTPS endpoint").fill("https://hooks.example.com/h");
  await page.getByRole("button", { name: "Turn on alerts" }).click();
  await expect(page.getByText("You're set. Save this link to change or stop your alerts:")).toBeVisible({ timeout: 20_000 });
  expect(sent).toEqual([
    { provider: "ovh", server_type: "24sk102", location: "*" },
    { provider: "ovh", server_type: "24sk102-sgp", location: "*" },
  ]);
});

test("a later OVHcloud cell offers an alert first", async ({ page }) => {
  await page.goto("/ovh/");
  await page.getByRole("button", { name: "KS-1 not in stock in Beauharnois, delivered in about 72h: order or get an alert" }).click();
  const panel = page.getByRole("dialog", { name: "KS-1 in Beauharnois" });
  await expect(panel).toContainText(
    "OVHcloud reports KS-1 not in stock in Beauharnois. An order placed now is delivered in about 72h, at €20.90/mo.",
  );
  const alert = panel.getByRole("button", { name: "Get an alert when it's in stock" });
  await expect(alert).toHaveClass(/btn--primary/);
  await expect(panel.getByRole("link", { name: "Order at OVHcloud" })).not.toHaveClass(/btn--primary/);

  await alert.click();
  await expect(panel).toBeHidden();
  await expect(page).toHaveURL(/\/ovh\/\?type=24sk102&location=bhs#get-alerts$/);
  await expect(page.getByRole("list", { name: "Watching" })).toContainText("KS-1 · Beauharnois");
});

test("an OVHcloud setup link pre-fills the form on the OVHcloud page", async ({ page }) => {
  const target = "https://hooks.example.com/h";
  const draft = { v: 1, channel: "webhook", target, watches: [{ server_type: "24sk102", location: "bhs", provider: "ovh" }] };
  await page.goto(setupLink(draft).replace(/^\//, "/ovh/"));

  await expect(page.locator(".draft-card code")).toHaveText(`Webhook: ${target}`);
  await expect(page.getByRole("list", { name: "Watching" })).toContainText("KS-1 · Beauharnois");
  await expect(page.getByRole("radio", { name: "Webhook" })).toBeChecked();
  await expect(page.getByLabel("Your HTTPS endpoint")).toHaveValue(target);
  await expect(page).not.toHaveURL(/#setup/);
});

const otherProviders = (() => {
  const hetzner = draftOf("https://hooks.example.com/h");
  const ovh = { ...hetzner, watches: [{ server_type: "24sk102", location: "bhs", provider: "ovh" }] };
  const mixed = { ...hetzner, watches: [...hetzner.watches, ...ovh.watches] };
  return [
    ["a Hetzner setup link on the OVHcloud page", setupLink(hetzner).replace(/^\//, "/ovh/")],
    ["an OVHcloud setup link on the Hetzner page", setupLink(ovh)],
    ["a setup link that mixes providers", setupLink(mixed)],
  ] as const;
})();
for (const [name, link] of otherProviders) {
  test(`${name} is refused aloud`, async ({ page }) => {
    await page.goto(link);
    await expect(page.getByText("That setup link couldn't be used, so the form is empty. Pick what to watch below.")).toBeVisible();
    await expect(page).not.toHaveURL(/#setup/);
    await expect(page.locator(".draft-card")).toHaveCount(0);
    await expect(page.getByRole("list", { name: "Watching" })).toHaveCount(0);
    await expect(page.getByRole("radio", { name: "Webhook" })).not.toBeChecked();
  });
}

test("a provider the API does not track says so", async ({ page }) => {
  // The API's own answer (internal/httperr): a 404 alone does not say it.
  const body = JSON.stringify({ error: "That provider is not tracked here.", code: "unknown_provider" });
  const unknown = { status: 404, headers: cors, contentType: "application/json", body };
  const answered = /\/api\/v1\/availability(\/stream)?\?provider=ovh$/;
  const stream = page.waitForResponse((r) => /\/availability\/stream\?provider=ovh$/.test(r.url()));
  await page.route(/\/availability\/stream\?provider=ovh$/, (route) => route.fulfill(unknown));
  // The page opens the stream while the board loads and closes it once the board says
  // "not tracked": the board answers last, so the stream is answered before it closes.
  await page.route(/\/availability\?provider=ovh$/, async (route) => {
    await stream;
    await route.fulfill(unknown);
  });
  // The browser logs each 404 it is answered; only those two are expected.
  const expected: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error" && answered.test(m.location().url)) expected.push(m.text());
  });
  await page.goto("/ovh/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("This ServerSnag does not track OVHcloud.");
  await expect(page.getByRole("link", { name: "See the Hetzner Cloud board." })).toHaveAttribute("href", "/");
  await expect(page.locator("h1")).toHaveCount(1);
  await expect(page.getByText("Checking OVHcloud now.")).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Get an alert", exact: true })).toHaveCount(0);
  // A response can arrive before the browser logs it: wait for both lines.
  await expect.poll(() => expected.length).toBe(2);
  for (const text of expected) problems.splice(problems.indexOf(text), 1);
});

test("a bare 404 for the board is an outage, not a provider the API does not track", async ({ page }) => {
  // What a proxy or a wrong API address answers: no body, no code.
  const answered = /\/api\/v1\/availability(\/stream)?$/;
  await page.route(answered, (route) => route.fulfill({ status: 404, headers: cors }));
  const expected: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error" && answered.test(m.location().url)) expected.push(m.text());
  });
  await page.goto("/");
  // The board retries once before it shows the error, as for any outage.
  await expect(page.getByText("We can't reach ServerSnag right now. The board retries every 30 seconds.")).toBeVisible();
  await expect(page.getByText("This ServerSnag does not track Hetzner Cloud.")).toHaveCount(0);
  await expect(page.locator("#get-alerts")).toBeVisible();
  // Leave before the next retry or reconnect logs another 404.
  await page.goto("about:blank");
  for (const text of expected) problems.splice(problems.indexOf(text), 1);
});

test("the board waits for the API's groups", async ({ page }) => {
  // An API from before groups: neither the board nor the stream's snapshot has them.
  const boardWithoutGroups = async (url: string) => {
    const board = await (await page.request.get(url)).json();
    delete board.groups;
    return board;
  };
  await page.route(/\/api\/v1\/availability$/, async (route) =>
    route.fulfill({ headers: cors, json: await boardWithoutGroups(route.request().url()) }),
  );
  let streams = 0;
  await page.route(/\/api\/v1\/availability\/stream$/, async (route) => {
    streams++;
    const board = await boardWithoutGroups(route.request().url().replace("/availability/stream", "/availability"));
    await route.fulfill({ headers: cors, contentType: "text/event-stream", body: `event: snapshot\ndata: ${JSON.stringify(board)}\n\n` });
  });
  await page.goto("/");
  // The verdict is in, so the board's answer is too.
  await expect(page.getByRole("status").first()).toContainText("orderable right now");
  await expect.poll(() => streams).toBeGreaterThan(0);
  await expect(page.getByText("Loading the board…")).toBeVisible();
  await expect(page.locator("table")).toHaveCount(0);
});

test("a sold-out OVHcloud cell fills the form and an alert covers it", async ({ page }) => {
  await page.goto("/ovh/");
  await page.getByRole("button", { name: /^KS-1 sold out in London/ }).click();
  await expect(page).toHaveURL(/\/ovh\/\?type=24sk102&location=lon#get-alerts$/);
  await expect(page.getByRole("list", { name: "Watching" }).getByRole("listitem")).toHaveText([/^KS-1 · London/]);

  await page.getByText("Webhook", { exact: true }).click();
  await page.getByLabel("Your HTTPS endpoint").fill(hookURL);
  const before = hooks.length;
  const sent = await sentWatches(page, "POST", /\/api\/v1\/subscriptions$/);
  await page.getByRole("button", { name: "Turn on alerts" }).click();

  await expect(page.getByText("You're set. Save this link to change or stop your alerts:")).toBeVisible({ timeout: 20_000 });
  expect(sent()).toEqual([{ provider: "ovh", server_type: "24sk102", location: "lon" }]);
  ovhManageURL = (await page.locator(".linkbox code").textContent()) ?? "";
  ovhSecret = (await page.locator("code.secret").textContent()) ?? "";
  expect(ovhManageURL).toMatch(/\/manage\/#t=/);
  expect(ovhSecret).toMatch(/^[0-9a-f]{64}$/);
  expect(ovhSecret).not.toBe(secret);
  await expect(() => expect(hooks.slice(before).some((h) => h.event === "test" && signedWith(h, ovhSecret))).toBe(true)).toPass();
});

test("an OVHcloud restock turns the cell live and opens an OVHcloud panel", async ({ page, request }) => {
  await page.goto("/ovh/");
  await expect(page.getByRole("button", { name: "KS-1 sold out in London, never seen orderable: get an alert" })).toBeVisible();
  await live(page);
  await page.evaluate(() => ((window as unknown as { marker: number }).marker = 1));
  const before = hooks.length;

  expect((await request.post(fakeOVH + ks1London)).status()).toBe(204);

  const cell = page.getByRole("button", { name: "KS-1 orderable in London: order it" });
  await expect(cell).toBeVisible();
  expect(await page.evaluate(() => (window as unknown as { marker?: number }).marker), "the page reloaded").toBe(1);

  await expect(() => {
    const alert = hooks.slice(before).find((h) => h.event === "availability.available" && h.body.includes('"provider":"ovh"'));
    expect(alert).toBeTruthy();
    expect(signedWith(alert as Hook, ovhSecret)).toBe(true);
    expect(JSON.parse((alert as Hook).body)).toMatchObject({ provider: "ovh", server_type: "24sk102", location: "lon" });
  }).toPass({ timeout: 10_000 });

  await cell.click();
  const panel = page.getByRole("dialog", { name: "KS-1 in London" });
  await expect(panel).toContainText(
    "OVHcloud reports KS-1 orderable in London at €20.90/mo. Order it soon: it can sell out again before your order goes through.",
  );
  await expect(panel).toContainText("Plan 24sk102. The price includes Irish VAT. OVHcloud's one-off setup fee is not shown.");
  await expect(panel.getByRole("link", { name: "Order at OVHcloud" })).toHaveAttribute("href", "https://eco.ovhcloud.com/en-ie/kimsufi/ks-1/");
  await expect(panel.getByRole("button", { name: "Copy hcloud command" })).toHaveCount(0);
  await page.getByRole("button", { name: "Close" }).click();
  await expect(panel).toBeHidden();
});

test("the manage page keeps a watch's provider", async ({ page }) => {
  await page.goto(ovhManageURL);
  const watching = page.getByRole("list", { name: "Watching" });
  await expect(watching.getByRole("listitem")).toHaveText([/^KS-1 · London/]);

  // The picker loads OVHcloud's servers once it is chosen.
  const provider = page.getByRole("combobox", { name: "Provider", exact: true });
  await provider.selectOption({ label: "OVHcloud" });
  await expect(page.getByRole("combobox", { name: "Server", exact: true }).locator('optgroup[label="Kimsufi"] option')).toHaveText(["KS-1"]);

  await provider.selectOption({ label: "Hetzner Cloud" });
  await page.getByRole("combobox", { name: "Server type", exact: true }).selectOption("cax11");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await expect(watching).toContainText("CAX11 · any location");

  const sent = await sentWatches(page, "PATCH", /\/api\/v1\/subscriptions\/me$/);
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page.getByText("Saved.")).toBeVisible();
  expect(sent()).toEqual([
    { provider: "ovh", server_type: "24sk102", location: "lon" },
    { provider: "hetzner", server_type: "cax11", location: "*" },
  ]);

  await page.reload();
  await expect(watching.getByRole("listitem")).toHaveText([/^KS-1 · London/, /^CAX11 · any location/]);

  page.once("dialog", (d) => void d.accept());
  await page.getByRole("button", { name: "Stop all alerts" }).click();
  await expect(page.getByText("Done. You won't get any more alerts from ServerSnag.")).toBeVisible();
});

// Measured before the web fonts load, text has the fallback font's width.
const fontsReady = (page: Page) =>
  page.evaluate(async () => {
    await document.fonts.ready;
  });

test("no Hetzner specs line wraps", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/");
  await expect(page.locator("tbody th[scope=row] .specs").first()).toBeVisible();
  await fontsReady(page);
  const lines = await page.locator(".board .specs").evaluateAll((els) =>
    els.map((el) => el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).fontSize)),
  );
  expect(lines.length).toBeGreaterThan(0);
  // One line is about 1.5 times the font size; two would be 3.
  for (const h of lines) expect(h).toBeLessThan(2);
});

test("on a desktop screen no OVHcloud table scrolls sideways", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/ovh/");
  await expect(page.locator("tbody th[scope=row] .specs").first()).toBeVisible();
  await fontsReady(page);
  const overflow = await page.locator(".board-wrap").evaluateAll((els) => els.map((el) => el.scrollWidth - el.clientWidth));
  expect(overflow.length).toBeGreaterThan(0);
  for (const o of overflow) expect(o).toBeLessThanOrEqual(0);
});

test("on a phone screen the OVHcloud page does not scroll sideways, a table wider than the screen does", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await page.goto("/ovh/");
  await expect(page.locator("tbody th[scope=row] .type").first()).toBeVisible();
  await fontsReady(page);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
  const wraps = await page.locator(".board-wrap").evaluateAll((els) =>
    els.map((el) => ({ wider: el.scrollWidth > el.clientWidth, scrolls: getComputedStyle(el).overflowX === "auto" })),
  );
  // At least one table is wider than the screen, and each that is scrolls inside its own box.
  expect(wraps.some((w) => w.wider)).toBe(true);
  for (const w of wraps) if (w.wider) expect(w.scrolls).toBe(true);
});
