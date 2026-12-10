// Looks up and filters the board the API sent. Nothing here sorts, folds,
// prices or decides what is orderable: that is the API's job.
import type { AvailabilityResponse, CellBody, GroupBody, LocationBody, RowBody } from "./types";

const pairKey = (serverType: string, location: string) => `${serverType}@${location}`;

export function pairIndex(cells: CellBody[]): Map<string, CellBody> {
  return new Map(cells.map((c) => [pairKey(c.server_type, c.location), c]));
}

/** The cell of whichever of the row's plan codes has one in the location. */
export function rowCell(row: RowBody, location: string, idx: Map<string, CellBody>): CellBody | undefined {
  for (const code of row.server_types) {
    const found = idx.get(pairKey(code, location));
    if (found) return found;
  }
  return undefined;
}

/** `range` is a group id; "" is All. Keeps the API's order; drops a group left with no rows. */
export function visibleGroups(groups: GroupBody[], range: string, orderableOnly: boolean): GroupBody[] {
  const out: GroupBody[] = [];
  for (const g of groups) {
    if (range !== "" && g.id !== range) continue;
    const rows = orderableOnly ? g.rows.filter((r) => r.orderable) : g.rows;
    if (rows.length > 0) out.push(rows === g.rows ? g : { ...g, rows });
  }
  return out;
}

export function findRow(data: AvailabilityResponse | undefined, plan: string): RowBody | undefined {
  for (const g of data?.groups ?? []) {
    const found = g.rows.find((r) => r.server_types.includes(plan));
    if (found) return found;
  }
  return undefined;
}

/** Where the row has a cell, in `data.locations` order. */
export function rowLocations(data: AvailabilityResponse, row: RowBody): LocationBody[] {
  const idx = pairIndex(data.cells);
  return data.locations.filter((l) => rowCell(row, l.name, idx) !== undefined);
}

/** The location a code names; a code the board lacks stands for itself. */
export function placeOf(data: AvailabilityResponse, code: string): LocationBody {
  return data.locations.find((l) => l.name === code) ?? { name: code, city: code, country: "" };
}

/** The board cut to the rows that contain `plan`: cells, types and locations follow. Never mutates `data`. */
export function narrowToType(data: AvailabilityResponse, plan: string): AvailabilityResponse {
  const kept = (data.groups ?? [])
    .map((g) => ({ ...g, rows: g.rows.filter((r) => r.server_types.includes(plan)) }))
    .filter((g) => g.rows.length > 0);
  const codes = new Set(kept.flatMap((g) => g.rows.flatMap((r) => r.server_types)));
  const cells = data.cells.filter((c) => codes.has(c.server_type));
  const where = new Set(cells.map((c) => c.location));
  return {
    ...data,
    cells,
    server_types: data.server_types.filter((t) => codes.has(t.name)),
    locations: data.locations.filter((l) => where.has(l.name)),
    groups: kept.map((g) => ({ ...g, locations: g.locations.filter((l) => where.has(l)) })),
  };
}
