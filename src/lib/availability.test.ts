import { describe, expect, it } from "vitest";
import {
  applyChange,
  cellAria,
  cellLook,
  cellView,
  consoleUrl,
  hcloudCommand,
  legendEntries,
  orderClaim,
  orderSentence,
  priceLabel,
  relativeTime,
  specsLine,
  type CellLook,
  type OrderFacts,
} from "./availability";
import { checkedAt, hetznerBoard, ovhBoard, staleBoard } from "./fixtures";
import type { AvailabilityResponse, CellBody } from "./types";

const cell = (over: Partial<CellBody>): CellBody => ({
  server_type: "cax21",
  location: "fsn1",
  available: false,
  changed_at: "2026-11-11T10:00:00.000Z",
  last_available_at: null,
  price_monthly: "6.49",
  ...over,
});

const snap = (): AvailabilityResponse => ({
  checked_at: "2026-11-11T10:00:00.000Z",
  verdict: { headline: "h", detail: "d" },
  locations: [],
  server_types: [],
  cells: [cell({}), cell({ location: "nbg1" })],
});

describe("applyChange", () => {
  it("replaces a cell's state and leaves the groups as they were", () => {
    const before: AvailabilityResponse = {
      ...snap(),
      cells: [cell({ state: "sold_out" })],
      groups: [{ id: "", name: "", summary: "", priced: false, locations: ["fsn1"], rows: [{ name: "CAX21", specs: "", price: "", orderable: false, server_types: ["cax21"] }] }],
    };
    const groups = structuredClone(before.groups);
    const after = applyChange(before, cell({ available: true, state: "in_stock" }));
    expect(after.cells[0]?.state).toBe("in_stock");
    expect(after.groups).toEqual(groups);
  });

  it("replaces only the matching cell and leaves the input untouched", () => {
    const before = snap();
    const after = applyChange(before, cell({ available: true }));
    expect(after.cells[0]?.available).toBe(true);
    expect(after.cells[1]).toEqual(before.cells[1]);
    expect(before.cells[0]?.available).toBe(false);
  });

  it("appends a pair it has not seen", () => {
    const after = applyChange(snap(), cell({ location: "hel1", available: true }));
    expect(after.cells).toHaveLength(3);
  });
});

describe("relativeTime", () => {
  const now = new Date("2026-11-11T12:00:00.000Z");
  const ago = (ms: number) => new Date(now.getTime() - ms).toISOString();
  it.each([
    [null, "never"],
    [ago(30_000), "now"],
    [ago(40 * 60_000), "40m ago"],
    [ago(2 * 3_600_000), "2h ago"],
    [ago(3 * 86_400_000), "3d ago"],
  ])("%s → %s", (iso, want) => {
    expect(relativeTime(iso, now)).toBe(want);
  });
});

describe("cellView", () => {
  const now = new Date("2026-11-11T12:00:00.000Z");
  it("marks an orderable pair now", () => {
    expect(cellView(cell({ available: true }), now)).toEqual({ kind: "now", label: "now" });
  });
  it("shows a sold-out pair's last orderable time", () => {
    expect(cellView(cell({ last_available_at: "2026-11-11T10:00:00.000Z" }), now)).toEqual({ kind: "was", label: "2h ago" });
    expect(cellView(cell({}), now)).toEqual({ kind: "was", label: "never" });
  });
  it("shows a dash where Hetzner does not sell the type", () => {
    expect(cellView(undefined, now)).toEqual({ kind: "none", label: "–" });
  });
  it("on a stale board, shows when an orderable pair was last confirmed instead of now", () => {
    const confirmed = cell({ available: true, last_available_at: "2026-11-11T11:58:00.000Z" });
    expect(cellView(confirmed, now, true)).toEqual({ kind: "now", label: "2m ago" });
  });
  it("never labels a stale orderable pair now, even with a skewed clock", () => {
    const confirmed = cell({ available: true, last_available_at: "2026-11-11T11:59:50.000Z" });
    expect(cellView(confirmed, now, true)).toEqual({ kind: "now", label: "<1m ago" });
  });
  it("leaves a sold-out pair as it is on a stale board", () => {
    const sold = cell({ last_available_at: "2026-11-11T10:00:00.000Z" });
    expect(cellView(sold, now, true)).toEqual(cellView(sold, now, false));
  });
});

describe("orderClaim", () => {
  it("says Hetzner reports the pair orderable while the board is live", () => {
    expect(orderClaim("CAX21", "Falkenstein", "4.49")).toBe(
      "Hetzner reports CAX21 orderable in Falkenstein at €4.49/mo. Create it soon: it can sell out again before your order goes through.",
    );
    expect(orderClaim("CAX21", "Falkenstein", "")).toBe(
      "Hetzner reports CAX21 orderable in Falkenstein. Create it soon: it can sell out again before your order goes through.",
    );
  });
  it("on a stale board, says when Hetzner last reported it, not that it is orderable", () => {
    expect(orderClaim("CAX21", "Falkenstein", "4.49", "12m ago")).toBe(
      "Hetzner last reported CAX21 orderable in Falkenstein at €4.49/mo 12m ago, and has not answered since. The console shows whether it still is.",
    );
  });
});

describe("links", () => {
  it("match the alert's console URL and command", () => {
    expect(consoleUrl("cax21", "fsn1")).toBe("https://console.hetzner.com/create/server?type=cax21&location=fsn1");
    expect(hcloudCommand("cax21", "fsn1")).toBe("hcloud server create --type cax21 --location fsn1 --image debian-13 --name snagged");
  });
});

describe("labels", () => {
  it("formats Hetzner's gross price like the alerts", () => {
    expect(priceLabel("17.4900000000000000")).toBe("€17.49/mo");
    expect(priceLabel("")).toBe("");
    expect(priceLabel("0")).toBe("");
  });
  it("summarizes a server type's specs", () => {
    const t = { name: "cax21", description: "CAX21", cores: 4, memory_gb: 8, disk_gb: 80, architecture: "arm", cpu_type: "shared", category: "cost_optimized" };
    expect(specsLine(t)).toBe("4 vCPU Arm64 · 8 GB RAM · 80 GB disk");
    expect(specsLine({ ...t, architecture: "x86", memory_gb: 0.5 })).toBe("4 vCPU x86 · 0.5 GB RAM · 80 GB disk");
  });
});

describe("cellLook", () => {
  const now = new Date(checkedAt);
  const ovh = ovhBoard().cells;
  const pick = (type: string, location: string) => ovh.find((c) => c.server_type === type && c.location === location);

  it("maps each state to a look and an action, from the API's state alone", () => {
    expect(cellLook(pick("24sk102", "fra"), now)).toEqual({ kind: "now", label: "now", action: "order" });
    expect(cellLook(pick("24sk102", "gra"), now)).toEqual({ kind: "low", label: "low", action: "order" });
    expect(cellLook(pick("24sk102", "rbx"), now)).toEqual({ kind: "grey", label: "5m ago", action: "order" });
    expect(cellLook(pick("24sk202", "fra"), now)).toEqual({ kind: "later", label: "72h", action: "order" });
    expect(cellLook(pick("24ska01", "fra"), now)).toEqual({ kind: "was", label: "7h ago", action: "watch" });
    expect(cellLook(pick("24sk202", "gra"), now)).toEqual({ kind: "unknown", label: "?", action: "watch" });
    expect(cellLook(undefined, now)).toEqual({ kind: "none", label: "–", action: "none" });
  });
  it("shows the lead time of an in-stock cell in lower case", () => {
    expect(cellLook(cell({ available: true, state: "in_stock", lead_time: "24H" }), now)).toEqual({ kind: "now", label: "24h", action: "order" });
  });
  it("shows a sold-out cell that was never orderable as out", () => {
    expect(cellLook(cell({ state: "sold_out" }), now)).toEqual({ kind: "out", label: "out", action: "watch" });
  });
  it("never labels an unconfirmed cell now, even when the clock reads now", () => {
    const c = cell({ available: true, state: "unconfirmed", last_available_at: "2026-12-09T11:59:50.000Z" });
    expect(cellLook(c, now)).toEqual({ kind: "grey", label: "<1m ago", action: "order" });
  });
  it("does not read available or stock: only state", () => {
    expect(cellLook(cell({ available: true, stock: "available" }), now)).toEqual({ kind: "none", label: "–", action: "none" });
    expect(cellLook(cell({ available: true, state: "sold_out", stock: "available" }), now).kind).toBe("out");
  });
  it("looks the same on a stale board's cells as the API sent them", () => {
    const stale = staleBoard(ovhBoard()).cells;
    const looks = stale.map((c) => cellLook(c, now));
    expect(looks.filter((l) => l.kind === "grey")).toHaveLength(3);
    expect(looks.some((l) => l.kind === "now" || l.kind === "low")).toBe(false);
  });
});

describe("cellAria", () => {
  const now = new Date(checkedAt);
  const f = { providerName: "OVHcloud", ariaOrder: "order it", stale: false };
  const hf = { providerName: "Hetzner", ariaOrder: "create it", stale: false };
  const aria = (c: CellBody | undefined, look: CellLook, over = f) => cellAria("KS-1", "Frankfurt", look, c, over);
  const look = (c: CellBody | undefined) => cellLook(c, now);

  it("pins Hetzner's labels", () => {
    const sold = cell({ state: "sold_out" });
    expect(cellAria("CAX21", "Falkenstein", look(sold), sold, hf)).toBe("CAX21 sold out in Falkenstein, never seen orderable: get an alert");
    const open = cell({ available: true, state: "in_stock" });
    expect(cellAria("CAX21", "Falkenstein", look(open), open, hf)).toBe("CAX21 orderable in Falkenstein: create it");
    const grey = cell({ available: true, state: "unconfirmed", last_available_at: "2026-12-09T11:55:00.000Z" });
    expect(cellAria("CAX21", "Falkenstein", look(grey), grey, { ...hf, stale: true })).toBe(
      "CAX21 last reported orderable in Falkenstein 5m ago, availability unknown: create it",
    );
    const was = cell({ state: "sold_out", last_available_at: "2026-12-09T10:00:00.000Z" });
    expect(cellAria("CAX21", "Falkenstein", look(was), was, hf)).toBe("CAX21 sold out in Falkenstein, last orderable 2h ago: get an alert");
    expect(cellAria("CAX21", "Falkenstein", look(undefined), undefined, hf)).toBe("CAX21 is not sold in Falkenstein");
  });
  it("words every OVHcloud state", () => {
    const c = (s: Partial<CellBody>) => cell({ available: false, ...s });
    const cases: [CellBody | undefined, string][] = [
      [c({ available: true, state: "in_stock" }), "KS-1 orderable in Frankfurt: order it"],
      [c({ available: true, state: "in_stock", lead_time: "24H" }), "KS-1 orderable in Frankfurt, delivery 24h: order it"],
      [c({ available: true, state: "low" }), "KS-1 orderable in Frankfurt, few left: order it"],
      [c({ available: true, state: "unconfirmed", last_available_at: "2026-12-09T11:55:00.000Z" }), "KS-1 last reported orderable in Frankfurt 5m ago, not confirmed now: order it"],
      [c({ state: "later", lead_time: "72H" }), "KS-1 not in stock in Frankfurt, delivered in about 72h: order or get an alert"],
      [c({ state: "sold_out", last_available_at: "2026-12-09T05:00:00.000Z" }), "KS-1 sold out in Frankfurt, last orderable 7h ago: get an alert"],
      [c({ state: "sold_out" }), "KS-1 sold out in Frankfurt, never seen orderable: get an alert"],
      [c({ state: "unknown" }), "KS-1 in Frankfurt, OVHcloud does not say: get an alert"],
      [undefined, "KS-1 is not sold in Frankfurt"],
    ];
    for (const [cl, want] of cases) expect(aria(cl, look(cl))).toBe(want);
  });
  it("uses stale only to choose between an unconfirmed cell's two labels", () => {
    const c = cell({ available: true, state: "unconfirmed", last_available_at: "2026-12-09T11:55:00.000Z" });
    expect(aria(c, look(c), { ...f, stale: true })).toBe("KS-1 last reported orderable in Frankfurt 5m ago, availability unknown: order it");
    const live = cell({ available: true, state: "in_stock" });
    expect(aria(live, look(live), { ...f, stale: true })).toBe(aria(live, look(live)));
  });
});

describe("orderSentence", () => {
  const hetzner = (over: Partial<OrderFacts> = {}): OrderFacts => ({
    provider: "Hetzner",
    name: "CAX21",
    city: "Falkenstein",
    price: "4.49",
    state: "in_stock",
    lead: "",
    since: "",
    stale: false,
    phrases: { soon: "Create it soon", where: "The console" },
    ...over,
  });
  const ovh = (over: Partial<OrderFacts> = {}): OrderFacts =>
    hetzner({ provider: "OVHcloud", name: "KS-A", city: "Singapore", price: "67.64", phrases: { soon: "Order it soon", where: "OVHcloud's site" }, ...over });

  it("says Hetzner's two sentences as today, character for character", () => {
    for (const price of ["4.49", ""]) {
      expect(orderSentence(hetzner({ price }))).toBe(orderClaim("CAX21", "Falkenstein", price));
      expect(orderSentence(hetzner({ price, state: "unconfirmed", since: "12m ago", stale: true }))).toBe(
        orderClaim("CAX21", "Falkenstein", price, "12m ago"),
      );
    }
    expect(orderSentence(hetzner())).toBe(
      "Hetzner reports CAX21 orderable in Falkenstein at €4.49/mo. Create it soon: it can sell out again before your order goes through.",
    );
  });
  it("words OVHcloud's in_stock, low and unconfirmed", () => {
    expect(orderSentence(ovh())).toBe(
      "OVHcloud reports KS-A orderable in Singapore at €67.64/mo. Order it soon: it can sell out again before your order goes through.",
    );
    expect(orderSentence(ovh({ state: "low" }))).toBe(
      "OVHcloud reports KS-A orderable in Singapore, with few left, at €67.64/mo. Order it soon: it can sell out again before your order goes through.",
    );
    expect(orderSentence(ovh({ state: "unconfirmed", since: "5m ago" }))).toBe(
      "OVHcloud last reported KS-A orderable in Singapore at €67.64/mo 5m ago, and does not say now. OVHcloud's site shows whether it still is.",
    );
    expect(orderSentence(ovh({ state: "unconfirmed", since: "5m ago", stale: true }))).toBe(
      "OVHcloud last reported KS-A orderable in Singapore at €67.64/mo 5m ago, and has not answered since. OVHcloud's site shows whether it still is.",
    );
  });
  it("uses stale only to choose between the unconfirmed sentences", () => {
    expect(orderSentence(ovh({ stale: true }))).toBe(orderSentence(ovh()));
  });
  it("words later with the lead time as given", () => {
    expect(orderSentence(ovh({ state: "later", city: "Warsaw", lead: "72h", price: "258.29" }))).toBe(
      "OVHcloud reports KS-A not in stock in Warsaw. An order placed now is delivered in about 72h, at €258.29/mo.",
    );
  });
  it("leaves the price clause out when there is no price", () => {
    expect(orderSentence(ovh({ price: "" }))).toBe(
      "OVHcloud reports KS-A orderable in Singapore. Order it soon: it can sell out again before your order goes through.",
    );
    expect(orderSentence(ovh({ price: "", state: "low" }))).toBe(
      "OVHcloud reports KS-A orderable in Singapore, with few left. Order it soon: it can sell out again before your order goes through.",
    );
    expect(orderSentence(ovh({ price: "", state: "unconfirmed", since: "5m ago" }))).toBe(
      "OVHcloud last reported KS-A orderable in Singapore 5m ago, and does not say now. OVHcloud's site shows whether it still is.",
    );
    expect(orderSentence(ovh({ price: "", state: "later", lead: "72h" }))).toBe(
      "OVHcloud reports KS-A not in stock in Singapore. An order placed now is delivered in about 72h.",
    );
  });
});

describe("legendEntries", () => {
  const today = [
    { sample: "now", kind: "now", text: "orderable" },
    { sample: "2h ago", kind: "was", text: "last orderable" },
    { sample: "–", kind: "none", text: "not sold there" },
  ];
  it("on Hetzner's board, including its never-orderable cell, is exactly today's three entries", () => {
    expect(legendEntries(hetznerBoard().cells, "Hetzner")).toEqual(today);
  });
  it("puts the last-check entry first while a cell is unconfirmed", () => {
    expect(legendEntries(staleBoard(hetznerBoard()).cells, "Hetzner")).toEqual([
      { sample: "2m ago", kind: "grey", text: "orderable at the last check" },
      ...today,
    ]);
  });
  it("adds low, later and unknown after today's entries, only while the board holds them", () => {
    expect(legendEntries(ovhBoard().cells, "OVHcloud")).toEqual([
      { sample: "2m ago", kind: "grey", text: "orderable at the last check" },
      ...today,
      { sample: "low", kind: "low", text: "few left" },
      { sample: "72h", kind: "later", text: "delivered later" },
      { sample: "?", kind: "unknown", text: "OVHcloud doesn't say" },
    ]);
    const only = ovhBoard().cells.filter((c) => c.state === "later");
    expect(legendEntries(only, "OVHcloud").map((e) => e.kind)).toEqual(["now", "was", "none", "later"]);
  });
  it("has no entry for sold out", () => {
    expect(legendEntries([cell({ state: "sold_out" })], "OVHcloud").some((e) => e.sample === "out")).toBe(false);
  });
});
