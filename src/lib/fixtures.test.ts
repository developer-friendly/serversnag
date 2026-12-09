import { describe, expect, it } from "vitest";
import { hetznerBoard, ovhBoard, staleBoard } from "./fixtures";

describe("fixtures", () => {
  it("gives every cell a state", () => {
    for (const b of [hetznerBoard(), ovhBoard()]) expect(b.cells.every((c) => c.state)).toBe(true);
  });

  it("shapes Hetzner as one unnamed, unpriced group with empty notes", () => {
    const b = hetznerBoard();
    expect(b.groups).toHaveLength(1);
    expect(b.groups?.[0]).toMatchObject({ id: "", name: "", summary: "", priced: false });
    expect([b.price_note, b.alert_note]).toEqual(["", ""]);
  });

  it("shapes OVHcloud as named, priced groups holding every state but one", () => {
    const b = ovhBoard();
    expect(b.groups?.map((g) => [g.name, g.priced])).toEqual([["Kimsufi", true], ["Rise", true]]);
    expect(new Set(b.cells.map((c) => c.state))).toEqual(new Set(["in_stock", "low", "unconfirmed", "later", "unknown", "sold_out"]));
    expect(b.groups?.[0]?.rows[1]?.server_types).toHaveLength(2);
  });

  it("turns available cells unconfirmed and orders nothing on a stale board", () => {
    const b = staleBoard(ovhBoard());
    expect(b.stale).toBe(true);
    expect(b.cells.filter((c) => c.available).every((c) => c.state === "unconfirmed")).toBe(true);
    expect(b.groups?.flatMap((g) => g.rows).some((r) => r.orderable)).toBe(false);
  });
});
