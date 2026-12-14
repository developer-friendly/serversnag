/**
 * Directory and share images from the real site: `bun run store` boots the stack
 * (e2e/run.sh) and writes 1280x800 screenshots and the 512px logo to store/
 * (git-ignored), and the 1200x630 share image to public/og.png, which the site
 * serves. The boards show the fake providers' data, never a real outage.
 */
import { copyFile, mkdir, readFile } from "node:fs/promises";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";

const ROOT = path.join(import.meta.dirname, "..");
const OUT = path.resolve(process.env.STORE_DIR ?? path.join(ROOT, "store"));

test.skip(process.env.STORE !== "1", "STORE=1 only");
test.use({ viewport: { width: 1280, height: 800 }, colorScheme: "dark" });

async function shot(page: Page, file: string) {
  await page.mouse.move(0, 0);
  await page.screenshot({ path: path.join(OUT, file) });
}

const font = async (file: string) =>
  `url(data:font/woff2;base64,${(await readFile(path.join(ROOT, "public/fonts", file))).toString("base64")})`;

// What serversnag.com offers (its /api/v1/meta). The local API has no Telegram
// bot or VAPID keys, so the form would leave those two channels out.
const CHANNELS = ["telegram", "webpush", "email", "ntfy", "discord", "slack", "webhook"];

test("store images", async ({ page, request }) => {
  await mkdir(OUT, { recursive: true });
  await copyFile(path.join(ROOT, "public/icons/icon-512.png"), path.join(OUT, "logo-512.png"));
  await page.route("**/api/v1/meta", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), channels: CHANNELS, telegram_bot: "ServerSnagBot" } });
  });

  await page.goto("/");
  await expect(page.getByText("Reconnecting to live updates")).toHaveCount(0);
  const soldOut = page.getByRole("button", { name: /CAX21 sold out in Falkenstein/ });
  await expect(soldOut).toBeVisible();
  await shot(page, "01-board.png");

  await soldOut.click();
  await expect(page.getByRole("list", { name: "Watching" })).toContainText("CAX21 · Falkenstein");
  await expect(page.getByText("Verifying")).toHaveCount(0, { timeout: 20_000 });
  // The form's heading near the top, with the board's last row out of view: with
  // Telegram picked the page ends too soon for that, so it gets room below the footer.
  await page.addStyleTag({ content: "body { padding-bottom: 120px; }" });
  await page.evaluate(() => window.scrollBy(0, document.getElementById("get-alerts-title")!.getBoundingClientRect().top - 40));
  await shot(page, "02-alert.png");

  // The moment it exists for: the fake provider brings CAX21 back in Falkenstein.
  await page.goto("/");
  await expect(page.getByText("Reconnecting to live updates")).toHaveCount(0);
  expect((await request.post(`${process.env.E2E_FAKE_HETZNER_URL}/flip?pair=cax21@fsn1`)).ok()).toBe(true);
  await page.getByRole("button", { name: "CAX21 orderable in Falkenstein: create it" }).click();
  await expect(page.getByRole("dialog", { name: "CAX21 in Falkenstein" })).toBeVisible();
  await shot(page, "03-comeback.png");

  await page.goto("/ovh/");
  await expect(page.getByRole("heading", { name: "Kimsufi" })).toBeVisible();
  await shot(page, "04-ovhcloud.png");

  await page.goto("/docs/mcp/");
  await expect(page.getByRole("heading", { name: "Connect an AI assistant" })).toBeVisible();
  await shot(page, "05-mcp.png");

  // The share image: brand and promise only, so it changes when the copy does.
  // Every page shares it, so it holds for every provider: no "within seconds".
  const og = await page.context().newPage();
  await og.setViewportSize({ width: 1200, height: 630 });
  await og.setContent(`<!doctype html><html><head><style>
    @font-face { font-family: Plex; font-weight: 400; src: ${await font("IBMPlexSans-Regular-Latin1.woff2")}; }
    @font-face { font-family: Plex; font-weight: 600; src: ${await font("IBMPlexSans-SemiBold-Latin1.woff2")}; }
    * { box-sizing: border-box; }
    body { margin: 0; width: 1200px; height: 630px; padding: 72px 80px; display: flex; flex-direction: column;
      justify-content: space-between; background: #0e1216; color: #e6ebf0; font-family: Plex, sans-serif; }
    .brand { display: flex; align-items: center; gap: 14px; font-size: 30px; font-weight: 600; }
    .brand i { width: 26px; height: 26px; border-radius: 6px; background: #ffb83d; }
    h1 { margin: 0 0 22px; max-width: 960px; font-size: 76px; font-weight: 600; line-height: 1.06; letter-spacing: -0.02em; }
    p { margin: 0; font-size: 27px; line-height: 1.45; color: #8d99a6; }
  </style></head><body>
    <div class="brand"><i></i>ServerSnag</div>
    <div><h1>Get an alert when a sold-out server is back</h1>
      <p>Hetzner Cloud and OVHcloud. Free, no account.<br>Telegram, push, email, ntfy, Discord, Slack or a webhook.</p></div>
  </body></html>`);
  await og.evaluate(() => document.fonts.ready);
  await og.screenshot({ path: path.join(ROOT, "public/og.png") });
});
