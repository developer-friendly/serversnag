import { describe, expect, it } from "vitest";
import { findRow, narrowToType, pairIndex, placeOf, rowCell, rowLocations, visibleGroups } from "./board";
import { hetznerBoard, ovhBoard } from "./fixtures";
import type { AvailabilityResponse } from "./types";

const rowNamed = (data: AvailabilityResponse, name: string) => {
  const found = findRow(data, data.groups!.flatMap((g) => g.rows).find((r) => r.name === name)!.server_types[0]!);
  if (!found) throw new Error(`no row ${name}`);
  return found;
};

describe("pairIndex and rowCell", () => {
  it("returns the cell of the plan code that has one, per location", () => {
    const data = ovhBoard();
    const idx = pairIndex(data.cells);
    const ks2 = rowNamed(data, "KS-2");
    expect(rowCell(ks2, "fra", idx)?.server_type).toBe("24sk202");
    expect(rowCell(ks2, "gra", idx)?.server_type).toBe("24sk202");
    expect(rowCell(ks2, "rbx", idx)).toBeUndefined();
  });

  it("picks the other plan code where only it has a cell", () => {
    const data = ovhBoard();
    data.cells = data.cells.filter((c) => !(c.server_type === "24sk202" && c.location === "fra"));
    expect(rowCell(rowNamed(data, "KS-2"), "fra", pairIndex(data.cells))?.server_type).toBe("24sk203");
  });
});

describe("visibleGroups", () => {
  it("returns every group for All and not orderable-only", () => {
    const { groups } = ovhBoard();
    expect(visibleGroups(groups!, "", false)).toEqual(groups);
  });

  it("narrows to one range by id", () => {
    const out = visibleGroups(ovhBoard().groups!, "rise", false);
    expect(out.map((g) => g.id)).toEqual(["rise"]);
  });

  it("drops rows that are not orderable and a group left empty, keeping the summary as sent", () => {
    const out = visibleGroups(ovhBoard().groups!, "", true);
    expect(out.map((g) => g.id)).toEqual(["kimsufi"]);
    expect(out[0]!.rows.map((r) => r.name)).toEqual(["KS-1"]);
    expect(out[0]!.summary).toBe("2 servers · 1 orderable");
  });

  it("is empty when every row is hidden", () => {
    const groups = hetznerBoard().groups!.map((g) => ({ ...g, rows: g.rows.map((r) => ({ ...r, orderable: false })) }));
    expect(visibleGroups(groups, "", true)).toEqual([]);
  });

  it("does not mutate its input", () => {
    const groups = ovhBoard().groups!;
    const before = structuredClone(groups);
    visibleGroups(groups, "", true);
    expect(groups).toEqual(before);
  });
});

describe("findRow", () => {
  it("finds the row holding a plan code in any group", () => {
    expect(findRow(ovhBoard(), "24ska01")?.name).toBe("RISE-1");
    expect(findRow(ovhBoard(), "24sk203")?.name).toBe("KS-2");
  });

  it("is undefined for an unknown code, no board, or a board without groups", () => {
    expect(findRow(ovhBoard(), "nope")).toBeUndefined();
    expect(findRow(undefined, "24sk102")).toBeUndefined();
    expect(findRow({ ...ovhBoard(), groups: undefined }, "24sk102")).toBeUndefined();
  });
});

describe("rowLocations", () => {
  it("lists only the locations where the row has a cell, in board order", () => {
    const data = ovhBoard();
    expect(rowLocations(data, rowNamed(data, "KS-1")).map((l) => l.name)).toEqual(["fra", "gra", "rbx"]);
    expect(rowLocations(data, rowNamed(data, "KS-2")).map((l) => l.name)).toEqual(["fra", "gra"]);
    expect(rowLocations(data, rowNamed(data, "RISE-1")).map((l) => l.name)).toEqual(["fra"]);
  });
});

describe("placeOf", () => {
  it("returns the location entry for a code", () => {
    expect(placeOf(ovhBoard(), "gra")).toEqual({ name: "gra", city: "Gravelines", country: "FR" });
  });

  it("shows a code missing from the board as itself", () => {
    expect(placeOf(ovhBoard(), "sbg")).toEqual({ name: "sbg", city: "sbg", country: "" });
  });
});

describe("narrowToType", () => {
  it("keeps one row, its locations and the group", () => {
    const out = narrowToType(hetznerBoard(), "cax21");
    expect(out.groups).toHaveLength(1);
    expect(out.groups![0]!.rows.map((r) => r.name)).toEqual(["CAX21"]);
    expect(out.groups![0]!.locations).toEqual(["fsn1", "nbg1"]);
    expect(out.locations.map((l) => l.name)).toEqual(["fsn1", "nbg1"]);
    expect(out.cells.map((c) => c.server_type)).toEqual(["cax21", "cax21"]);
    expect(out.server_types.map((t) => t.name)).toEqual(["cax21"]);
  });

  it("cuts locations to where the narrowed row has a cell, and keeps every plan code of the row", () => {
    const out = narrowToType(ovhBoard(), "24sk203");
    expect(out.groups!.map((g) => g.id)).toEqual(["kimsufi"]);
    expect(out.groups![0]!.rows.map((r) => r.name)).toEqual(["KS-2"]);
    expect(out.groups![0]!.rows[0]!.server_types).toEqual(["24sk202", "24sk203"]);
    expect(out.groups![0]!.locations).toEqual(["fra", "gra"]);
    expect(out.locations.map((l) => l.name)).toEqual(["fra", "gra"]);
    expect(out.server_types.map((t) => t.name)).toEqual(["24sk202", "24sk203"]);
    expect(out.cells.every((c) => c.server_type === "24sk202" || c.server_type === "24sk203")).toBe(true);
    expect(out.cells).toHaveLength(3);
  });

  it("returns no groups for an unknown plan", () => {
    const out = narrowToType(hetznerBoard(), "nope");
    expect(out.groups).toEqual([]);
    expect(out.cells).toEqual([]);
    expect(out.locations).toEqual([]);
  });

  it("never mutates its input", () => {
    const data = ovhBoard();
    const before = structuredClone(data);
    narrowToType(data, "24ska01");
    expect(data.groups).toEqual(before.groups);
    expect(data.locations).toEqual(before.locations);
    expect(data).toEqual(before);
  });
});

describe("a board without groups", () => {
  it("is treated as no groups by every helper", () => {
    const data: AvailabilityResponse = { ...hetznerBoard(), groups: undefined };
    expect(findRow(data, "cax11")).toBeUndefined();
    expect(narrowToType(data, "cax11").groups).toEqual([]);
  });
});
