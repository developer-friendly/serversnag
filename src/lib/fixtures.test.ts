import { describe, expect, it } from "vitest";
import { hetznerBoard, ovhBoard, staleBoard } from "./fixtures";

describe("fixtures", () => {
  it("gives every cell a state", () => {
    for (const b of [hetznerBoard(), ovhBoard()]) expect(b.cells.every((c) => c.state)).toBe(true);
  });

  it("shapes Hetzner as one unnamed, priced group with a price note", () => {
    const b = hetznerBoard();
    expect(b.groups).toHaveLength(1);
    expect(b.groups?.[0]).toMatchObject({ id: "", name: "", summary: "", priced: true });
    expect([b.price_note, b.alert_note]).toEqual(["The price excludes VAT.", ""]);
  });

  it("labels every priced cell as the API does", () => {
    expect(hetznerBoard().cells.map((c) => c.price_label)).toEqual(["€3.79/mo", "€6.49/mo", "€7.49/mo"]);
    expect(ovhBoard().cells[0]?.price_label).toBe("€20.90/mo");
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
