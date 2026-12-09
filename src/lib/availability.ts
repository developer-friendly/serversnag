import type { AvailabilityResponse, CellBody, CellState, ServerTypeBody } from "./types";

export type CellKind = "now" | "low" | "grey" | "later" | "was" | "out" | "unknown" | "none";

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

export interface CellLook {
  kind: CellKind;
  label: string;
  action: "order" | "watch" | "none";
}

// cellLook maps the API's state to a look. It reads nothing else: the API
// decides what is orderable, the site only draws it.
export function cellLook(cell: CellBody | undefined, now: Date): CellLook {
  switch (cell?.state) {
    case "in_stock":
      return { kind: "now", label: cell.lead_time ? cell.lead_time.toLowerCase() : "now", action: "order" };
    case "low":
      return { kind: "low", label: "low", action: "order" };
    case "unconfirmed": {
      const ago = cell.last_available_at ? relativeTime(cell.last_available_at, now) : "now";
      return { kind: "grey", label: ago === "now" ? "<1m ago" : ago, action: "order" };
    }
    case "later":
      return { kind: "later", label: (cell.lead_time ?? "").toLowerCase(), action: "order" };
    case "sold_out":
      return cell.last_available_at
        ? { kind: "was", label: relativeTime(cell.last_available_at, now), action: "watch" }
        : { kind: "out", label: "out", action: "watch" };
    case "unknown":
      return { kind: "unknown", label: "?", action: "watch" };
    default:
      return { kind: "none", label: "–", action: "none" };
  }
}

// cellAria is the screen-reader label of a cell. stale only chooses between
// the two labels of an unconfirmed cell.
export function cellAria(
  name: string,
  city: string,
  look: CellLook,
  cell: CellBody | undefined,
  f: { providerName: string; ariaOrder: string; stale: boolean },
): string {
  switch (look.kind) {
    case "now":
      return cell?.lead_time
        ? `${name} orderable in ${city}, delivery ${look.label}: ${f.ariaOrder}`
        : `${name} orderable in ${city}: ${f.ariaOrder}`;
    case "low":
      return `${name} orderable in ${city}, few left: ${f.ariaOrder}`;
    case "grey":
      return f.stale
        ? `${name} last reported orderable in ${city} ${look.label}, availability unknown: ${f.ariaOrder}`
        : `${name} last reported orderable in ${city} ${look.label}, not confirmed now: ${f.ariaOrder}`;
    case "later":
      return `${name} not in stock in ${city}, delivered in about ${look.label}: order or get an alert`;
    case "was":
      return `${name} sold out in ${city}, last orderable ${look.label}: get an alert`;
    case "out":
      return `${name} sold out in ${city}, never seen orderable: get an alert`;
    case "unknown":
      return `${name} in ${city}, ${f.providerName} does not say: get an alert`;
    case "none":
      return `${name} is not sold in ${city}`;
  }
}

export interface OrderFacts {
  provider: string;
  name: string;
  city: string;
  price: string;
  state: CellState;
  lead: string;
  since: string;
  stale: boolean;
  phrases: { soon: string; where: string };
}

// orderSentence is the order dialog's first sentence for a cell the dialog
// opens on (in_stock, low, unconfirmed, later). A sold-out or unknown cell
// opens the alert form instead, so it has no sentence. stale only chooses
// between the two unconfirmed sentences; lead is used as the cell shows it.
export function orderSentence(f: OrderFacts): string {
  const p = priceLabel(f.price);
  const at = p ? ` at ${p}` : "";
  const where = `${f.phrases.where} shows whether it still is.`;
  switch (f.state) {
    case "in_stock":
    case "low": {
      const few = f.state === "low" ? `, with few left${p ? "," : ""}` : "";
      return `${f.provider} reports ${f.name} orderable in ${f.city}${few}${at}. ${f.phrases.soon}: it can sell out again before your order goes through.`;
    }
    case "unconfirmed":
      return `${f.provider} last reported ${f.name} orderable in ${f.city}${at} ${f.since}, ${f.stale ? "and has not answered since" : "and does not say now"}. ${where}`;
    case "later":
      return `${f.provider} reports ${f.name} not in stock in ${f.city}. An order placed now is delivered in about ${f.lead}${p ? `, at ${p}` : ""}.`;
    default:
      return "";
  }
}

export interface LegendEntry {
  sample: string;
  kind: CellKind;
  text: string;
}

// legendEntries explains what the board shows: today's entries, then one for
// each further state the board currently holds.
export function legendEntries(cells: CellBody[], providerName: string): LegendEntry[] {
  const holds = (s: CellState) => cells.some((c) => c.state === s);
  return [
    ...(holds("unconfirmed") ? [{ sample: "2m ago", kind: "grey" as const, text: "orderable at the last check" }] : []),
    { sample: "now", kind: "now", text: "orderable" },
    { sample: "2h ago", kind: "was", text: "last orderable" },
    { sample: "–", kind: "none", text: "not sold there" },
    ...(holds("low") ? [{ sample: "low", kind: "low" as const, text: "few left" }] : []),
    ...(holds("later") ? [{ sample: "72h", kind: "later" as const, text: "delivered later" }] : []),
    ...(holds("unknown") ? [{ sample: "?", kind: "unknown" as const, text: `${providerName} doesn't say` }] : []),
  ];
}

// orderClaim is the order dialog's first sentence. since is set on a stale
// board (the API says so): the claim is then what Hetzner last reported.
export function orderClaim(name: string, city: string, price: string, since?: string): string {
  const at = priceLabel(price) ? ` at ${priceLabel(price)}` : "";
  return since
    ? `Hetzner last reported ${name} orderable in ${city}${at} ${since}, and has not answered since. The console shows whether it still is.`
    : `Hetzner reports ${name} orderable in ${city}${at}. Create it soon: it can sell out again before your order goes through.`;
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
