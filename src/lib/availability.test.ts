import { describe, expect, it } from "vitest";
import { applyChange, cellView, consoleUrl, hcloudCommand, orderClaim, priceLabel, relativeTime, specsLine } from "./availability";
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
