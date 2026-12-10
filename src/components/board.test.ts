// The board and its order panel, rendered to HTML as the pre-render does:
// both providers price their rows alike; OVHcloud's also has ranges to pick.
import { describe, expect, it } from "vitest";
import { createSSRApp, defineComponent, h, type Component } from "vue";
import { renderToString } from "vue/server-renderer";
import { cellLook } from "../lib/availability";
import { checkedAt, hetznerBoard, ovhBoard, staleBoard } from "../lib/fixtures";
import { providerById } from "../lib/providers";
import type { AvailabilityResponse, CellBody } from "../lib/types";
import AvailabilityBoard from "./AvailabilityBoard.vue";
import CellActions from "./CellActions.vue";

const now = new Date(checkedAt);

async function render(component: Component, props: Record<string, unknown>): Promise<string> {
  const app = createSSRApp({ render: () => h(component, props) });
  // The pages' router is not under test: a link is an anchor to its target.
  app.component(
    "RouterLink",
    defineComponent({ props: { to: { type: String, required: true } }, setup: (p, { slots }) => () => h("a", { href: p.to }, slots.default?.()) }),
  );
  return renderToString(app);
}

const board = (data: AvailabilityResponse, provider: string) => render(AvailabilityBoard, { data, now, provider });

const entities: Record<string, string> = { "&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": '"', "&#39;": "'" };
/** The text a reader gets: comments dropped, each tag a word break, entities decoded, whitespace collapsed. */
const text = (html: string) =>
  html
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<[^>]+>/g, " ")
    .replace(/&(amp|lt|gt|quot|#39);/g, (e) => entities[e] ?? e)
    .replace(/\s+/g, " ")
    .trim();
// Inline spans add no break, so the legend is read with its tags simply gone.
const legendOf = (html: string) => text((html.match(/<p class="legend muted"[^>]*>([\s\S]*?)<\/p>/)?.[1] ?? "").replace(/<[^>]+>/g, ""));
const ariaLabels = (html: string) => [...html.matchAll(/aria-label="([^"]*)"/g)].map((m) => m[1]);
const rowNames = (html: string) => [...html.matchAll(/class="type"[^>]*>([^<]*)</g)].map((m) => m[1]);

describe("AvailabilityBoard on Hetzner's board", () => {
  it("has no controls, group heading or small print", async () => {
    const html = await board(hetznerBoard(), "hetzner");
    expect(html).not.toContain("aria-pressed");
    expect(html).not.toContain('role="group"');
    expect(html).not.toContain('type="checkbox"');
    expect(html).not.toContain("Orderable only");
    expect(html).not.toContain("<h3");
    expect(html).not.toContain("Plan ");
  });

  it("prices each row like OVHcloud's board, \"from\" where locations differ", async () => {
    const html = await board(hetznerBoard(), "hetzner");
    expect(html).toContain('<th scope="col" class="price"');
    expect(text(html)).toContain("Server type Per month Falkenstein fsn1 Nuremberg nbg1");
    expect(text(html)).toContain("CAX11 2 vCPU Arm64 · 4 GB RAM · 40 GB disk €3.79 now –");
    expect(text(html)).toContain("CAX21 4 vCPU Arm64 · 8 GB RAM · 80 GB disk from €6.49 out 2h ago");
  });

  it("has no price column while the API sends no row price", async () => {
    const data = hetznerBoard();
    const unpriced = { ...data, groups: data.groups?.map((g) => ({ ...g, priced: false, rows: g.rows.map((r) => ({ ...r, price: "" })) })) };
    const html = await board(unpriced, "hetzner");
    expect(html).not.toContain("Per month");
    expect(text(html)).toContain("CAX11 2 vCPU Arm64 · 4 GB RAM · 40 GB disk now –");
  });

  it("reads today's legend, word for word", async () => {
    expect(legendOf(await board(hetznerBoard(), "hetzner"))).toBe(
      "now orderable · 2h ago last orderable · – not sold there. Pick a sold-out cell to get an alert.",
    );
    expect(legendOf(await board(staleBoard(hetznerBoard()), "hetzner"))).toBe(
      "2m ago orderable at the last check · now orderable · 2h ago last orderable · – not sold there. Pick a sold-out cell to get an alert.",
    );
  });

  it("keeps the last-check entry on a stale board with no available cell", async () => {
    const stale = staleBoard(hetznerBoard());
    const soldOut = { ...stale, cells: stale.cells.filter((c) => !c.available) };
    expect(legendOf(await board(soldOut, "hetzner"))).toBe(
      "2m ago orderable at the last check · now orderable · 2h ago last orderable · – not sold there. Pick a sold-out cell to get an alert.",
    );
  });

  it("keeps today's table: region label, corner, linked type names, cells", async () => {
    const html = await board(hetznerBoard(), "hetzner");
    expect(html).toMatch(/role="region" aria-label="Availability by server type and location" tabindex="0"/);
    expect(html).toContain('<th scope="col" class="corner"');
    expect(text(html)).toContain("Server type Per month Falkenstein fsn1 Nuremberg nbg1");
    expect(rowNames(html)).toEqual(["CAX11", "CAX21"]);
    expect(html).toContain('href="/types/cax11/"');
    expect(html).toContain('href="/types/cax21/"');
    expect(text(html)).toContain("CAX11 2 vCPU Arm64 · 4 GB RAM · 40 GB disk €3.79 now –");
    expect(text(html)).toContain("CAX21 4 vCPU Arm64 · 8 GB RAM · 80 GB disk from €6.49 out 2h ago");
    expect(ariaLabels(html)).toEqual([
      "Availability by server type and location",
      "CAX11 orderable in Falkenstein: create it",
      "CAX11 is not sold in Nuremberg",
      "CAX21 sold out in Falkenstein, never seen orderable: get an alert",
      "CAX21 sold out in Nuremberg, last orderable 2h ago: get an alert",
    ]);
    expect(html).toContain('title="Get an alert when CAX21 is back in Falkenstein"');
  });

  it("draws an unconfirmed cell on a stale board as the grey pill, worded as last reported", async () => {
    const html = await board(staleBoard(hetznerBoard()), "hetzner");
    expect(html).toMatch(/class="pill pill--stale"[^>]*aria-label="CAX11 last reported orderable in Falkenstein &lt;1m ago, availability unknown: create it"/);
  });
});

describe("AvailabilityBoard on OVHcloud's board", () => {
  it("shows the range chips with their row counts and the orderable-only box", async () => {
    const html = await board(ovhBoard(), "ovh");
    const chips = [...html.matchAll(/<button[^>]*aria-pressed="(true|false)"[^>]*>([\s\S]*?)<\/button>/g)].map((m) => [m[1], text(m[2]!)]);
    expect(chips).toEqual([
      ["true", "All 3"],
      ["false", "Kimsufi 2"],
      ["false", "Rise 1"],
    ]);
    expect(html).toMatch(/<label[^>]*><input type="checkbox"[^>]*> Orderable only<\/label>/);
  });

  it("names the range chips as one group, without the orderable-only box", async () => {
    const html = await board(ovhBoard(), "ovh");
    const group = html.match(/<div[^>]*role="group"[^>]*aria-label="Range"[^>]*>([\s\S]*?)<\/div>/)?.[1] ?? "";
    expect(group.match(/aria-pressed=/g)).toHaveLength(3);
    expect(group).not.toContain("checkbox");
  });

  it("heads each group with its name and summary, and prices each row", async () => {
    const html = await board(ovhBoard(), "ovh");
    expect(text(html)).toContain("Kimsufi 2 servers · 1 orderable");
    expect(text(html)).toContain("Rise 1 server · 0 orderable");
    expect(html.match(/Per month/g)).toHaveLength(2);
    expect(text(html)).toContain("Server Per month Frankfurt fra Gravelines gra Roubaix rbx");
    expect(text(html)).toContain("KS-2 Intel Xeon-E 2386G · 8 cores · 32 GB RAM · 1 TB disk from €29.90 72h ? –");
    expect(html).toContain('aria-label="Kimsufi availability by server and datacenter"');
    expect(html).toContain('aria-label="Rise availability by server and datacenter"');
  });

  it("names rows without linking them, and draws every state", async () => {
    const html = await board(ovhBoard(), "ovh");
    expect(rowNames(html)).toEqual(["KS-1", "KS-2", "RISE-1"]);
    expect(html).not.toContain('href="/types/');
    expect(html).toMatch(/class="pill pill--low"[^>]*aria-label="KS-1 orderable in Gravelines, few left: order it"/);
    expect(html).toMatch(/class="lead"[^>]*aria-label="KS-2 not in stock in Frankfurt, delivered in about 72h: order or get an alert"/);
    expect(html).toMatch(/class="was"[^>]*aria-label="KS-2 in Gravelines, OVHcloud does not say: get an alert"/);
    expect(legendOf(html)).toBe(
      "2m ago orderable at the last check · now orderable · 2h ago last orderable · – not sold there · low few left · 72h delivered later · ? OVHcloud doesn't say. Pick a sold-out cell to get an alert.",
    );
  });
});

describe("CellActions", () => {
  // stale is what the board said when the panel opened.
  const panel = (data: AvailabilityResponse, provider: string, cell: CellBody, stale = !!data.stale) => {
    const row = data.groups!.flatMap((g) => g.rows).find((r) => r.server_types.includes(cell.server_type))!;
    const location = data.locations.find((l) => l.name === cell.location)!;
    const words = providerById(provider)!;
    return render(CellActions, { cell, row, location, data, label: cellLook(cell, now).label, stale, provider: words, providerName: data.provider_name });
  };
  const cellOf = (data: AvailabilityResponse, type: string, location: string) => data.cells.find((c) => c.server_type === type && c.location === location)!;

  it("reads and links as today on Hetzner's board", async () => {
    const data = hetznerBoard();
    const html = await panel(data, "hetzner", cellOf(data, "cax11", "fsn1"));
    expect(html).toMatch(/<h2 id="pick-title"[^>]*>CAX11 in Falkenstein<\/h2>/);
    expect(text(html)).toContain(
      "Hetzner reports CAX11 orderable in Falkenstein at €3.79/mo. Create it soon: it can sell out again before your order goes through.",
    );
    expect(html).toMatch(/<a class="btn btn--primary" href="https:\/\/console\.hetzner\.com\/create\/server\?type=cax11&amp;location=fsn1"[^>]*>Create in Hetzner Console<\/a>/);
    expect(html).toContain(">hcloud server create --type cax11 --location fsn1 --image debian-13 --name snagged</code>");
    expect(text(html)).toContain("Copy hcloud command");
    expect(html).not.toContain("in stock");
  });

  it("on a stale Hetzner board, says what Hetzner last reported", async () => {
    const data = staleBoard(hetznerBoard());
    const html = await panel(data, "hetzner", cellOf(data, "cax11", "fsn1"));
    expect(text(html)).toContain(
      "Hetzner last reported CAX11 orderable in Falkenstein at €3.79/mo <1m ago, and has not answered since. The console shows whether it still is.",
    );
  });

  it("on Hetzner, prices the cell itself and says what the price includes", async () => {
    const data = hetznerBoard();
    const html = await panel(data, "hetzner", cellOf(data, "cax11", "fsn1"));
    expect(text(html)).toContain("Hetzner reports CAX11 orderable in Falkenstein at €3.79/mo. Create it soon");
    expect(text(html)).toContain("Plan cax11. The price excludes VAT.");
  });

  it("leaves the price out of the sentence when the API sends no label", async () => {
    const data = hetznerBoard();
    const { price_label: _, ...bare } = cellOf(data, "cax11", "fsn1");
    const html = await panel(data, "hetzner", bare);
    expect(text(html)).toContain("Hetzner reports CAX11 orderable in Falkenstein. Create it soon");
    expect(text(html)).not.toContain("/mo");
  });

  it("keeps the sentence it opened with when the board stops being stale", async () => {
    const opened = cellOf(staleBoard(hetznerBoard()), "cax11", "fsn1");
    // The board has recovered (stale cleared) while the panel still shows the cell it opened on.
    const html = await panel(hetznerBoard(), "hetzner", opened, true);
    expect(text(html)).toContain(
      "Hetzner last reported CAX11 orderable in Falkenstein at €3.79/mo <1m ago, and has not answered since. The console shows whether it still is.",
    );
    expect(text(html)).not.toContain("does not say now");
  });

  it("puts the alert first on a later cell, then the order button, then the small print", async () => {
    const data = ovhBoard();
    const html = await panel(data, "ovh", { ...cellOf(data, "24sk202", "fra"), order_url: "https://eco.ovhcloud.com/" });
    expect(text(html)).toContain(
      "KS-2 in Frankfurt OVHcloud reports KS-2 not in stock in Frankfurt. An order placed now is delivered in about 72h, at €29.90/mo. Get an alert when it's in stock Order at OVHcloud Plan 24sk202. The price includes Irish VAT. OVHcloud's one-off setup fee is not shown.",
    );
    expect(html).toMatch(/<button type="button" class="btn btn--primary"[^>]*> Get an alert when it&#39;s in stock <\/button>/);
    expect(html).not.toContain("<code");
  });

  it("links the order button to the cell's order URL, secondary on a later cell", async () => {
    const data = ovhBoard();
    const cell = { ...cellOf(data, "24sk202", "fra"), order_url: "https://eco.ovhcloud.com/en-ie/?display=list&range=kimsufi" };
    const html = await panel(data, "ovh", cell);
    expect(html).toMatch(/<a class="btn" href="https:\/\/eco\.ovhcloud\.com\/en-ie\/\?display=list&amp;range=kimsufi" target="_blank" rel="noopener"[^>]*>Order at OVHcloud<\/a>/);
  });

  it("draws no order button when the cell has no order URL", async () => {
    const data = ovhBoard();
    const html = await panel(data, "ovh", cellOf(data, "24sk102", "gra"));
    expect(html).not.toContain("<a");
    expect(text(html)).not.toContain("Order at OVHcloud");
  });

  it("words a low cell with few left, and shows the order button as primary", async () => {
    const data = ovhBoard();
    const html = await panel(data, "ovh", { ...cellOf(data, "24sk102", "gra"), order_url: "https://eco.ovhcloud.com/" });
    expect(text(html)).toContain(
      "OVHcloud reports KS-1 orderable in Gravelines, with few left, at €20.90/mo. Order it soon: it can sell out again before your order goes through.",
    );
    expect(html).toMatch(/<a class="btn btn--primary"[^>]*>Order at OVHcloud<\/a>/);
    expect(html).not.toContain("Get an alert when it");
  });
});
