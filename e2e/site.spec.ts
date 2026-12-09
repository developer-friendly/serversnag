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

const signed = (h: Hook) => h.signature === "sha256=" + createHmac("sha256", secret).update(h.body).digest("hex");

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
  await expect(page.getByRole("contentinfo").getByRole("link")).toHaveText(["Docs", "Privacy", "Terms", "Source"]);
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
