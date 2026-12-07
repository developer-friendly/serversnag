import type { AvailabilityResponse, CellBody, ServerTypeBody } from "./types";

export type CellKind = "now" | "was" | "none";

export interface CellView {
  kind: CellKind;
  label: string;
}

const same = (a: CellBody, b: CellBody) => a.server_type === b.server_type && a.location === b.location;

// applyChange returns a new snapshot with one pair's cell replaced (or added).
export function applyChange(snapshot: AvailabilityResponse, cell: CellBody): AvailabilityResponse {
  const found = snapshot.cells.some((c) => same(c, cell));
  const cells = found ? snapshot.cells.map((c) => (same(c, cell) ? cell : c)) : [...snapshot.cells, cell];
  return { ...snapshot, cells };
}

export function relativeTime(iso: string | null, now: Date): string {
  if (!iso) return "never";
  const s = Math.max(0, Math.floor((now.getTime() - Date.parse(iso)) / 1000));
  if (s < 60) return "now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86_400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86_400)}d ago`;
}

// cellView labels a cell. On a stale board (the API says so) an orderable
// cell shows when it was last confirmed, never "now".
export function cellView(cell: CellBody | undefined, now: Date, stale = false): CellView {
  if (!cell) return { kind: "none", label: "–" };
  if (!cell.available) return { kind: "was", label: relativeTime(cell.last_available_at, now) };
  if (!stale) return { kind: "now", label: "now" };
  const ago = relativeTime(cell.last_available_at, now);
  return { kind: "now", label: ago === "now" ? "<1m ago" : ago };
}

// Same links the alerts carry (internal/notify/format.go).
export const consoleUrl = (type: string, location: string) =>
  `https://console.hetzner.com/create/server?type=${encodeURIComponent(type)}&location=${encodeURIComponent(location)}`;

export const hcloudCommand = (type: string, location: string) =>
  `hcloud server create --type ${type} --location ${location} --image debian-13 --name snagged`;

// priceLabel and specsLine mirror the alert text (internal/notify/format.go).
export function priceLabel(gross: string): string {
  const f = Number.parseFloat(gross);
  return Number.isFinite(f) && f > 0 ? `€${f.toFixed(2)}/mo` : "";
}

export const specsLine = (t: ServerTypeBody) =>
  `${t.cores} vCPU ${t.architecture === "arm" ? "Arm64" : "x86"} · ${t.memory_gb} GB RAM · ${t.disk_gb} GB disk`;
