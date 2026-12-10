import { findRow, placeOf, rowCell } from "./board";
import { providerOf } from "./providers";
import type { AvailabilityResponse, CellBody, CreateResponse, RowBody, Watch } from "./types";

export type SetupState =
  | { kind: "editing" }
  | { kind: "submitting" }
  | { kind: "check_email" }
  | { kind: "open_url"; url: string }
  | { kind: "done"; manageUrl: string; secret: string }
  | { kind: "error"; message: string };

export type SetupEvent = { type: "submit" } | { type: "response"; body: CreateResponse } | { type: "error"; message: string };

export function setupReducer(state: SetupState, event: SetupEvent): SetupState {
  switch (event.type) {
    case "submit":
      return state.kind === "editing" || state.kind === "error" ? { kind: "submitting" } : state;
    case "error":
      return { kind: "error", message: event.message };
    case "response": {
      const { next, manage_url, webhook_secret } = event.body;
      if (next.kind === "check_email") return { kind: "check_email" };
      if (next.kind === "open_url") return { kind: "open_url", url: next.url };
      return { kind: "done", manageUrl: manage_url, secret: webhook_secret };
    }
  }
}

export const channelLabels: Record<string, string> = {
  telegram: "Telegram",
  webpush: "Browser",
  email: "Email",
  ntfy: "ntfy",
  discord: "Discord",
  slack: "Slack",
  webhook: "Webhook",
};

const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789";

// randomTopic suggests an ntfy topic nobody can guess: ntfy topics are public.
export function randomTopic(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(10));
  // ponytail: modulo bias of 256 % 36 is negligible for a topic name.
  return "serversnag-" + Array.from(bytes, (b) => alphabet[b % alphabet.length]).join("");
}

export const MAX_WATCHES = 50;

/** Two watches are the same only when provider, plan code and place all match. */
export const sameWatch = (a: Watch, b: Watch) =>
  providerOf(a) === providerOf(b) && a.server_type === b.server_type && a.location === b.location;

// toggleWatch adds a pair or removes it; it refuses to grow past max.
export function toggleWatch(watches: Watch[], w: Watch, max = MAX_WATCHES): Watch[] {
  if (watches.some((x) => sameWatch(x, w))) return watches.filter((x) => !sameWatch(x, w));
  return watches.length >= max ? watches : [...watches, w];
}

/** What watching a row somewhere asks for: "*" is one watch per plan code of the row (the
 * API's rule); a place is the one watch of that cell's plan code, none without a cell. */
export function watchesFor(row: RowBody, location: string, provider: string, idx: Map<string, CellBody>): Watch[] {
  if (location === "*") return row.server_types.map((server_type) => ({ provider, server_type, location }));
  const cell = rowCell(row, location, idx);
  return cell ? [{ provider, server_type: cell.server_type, location }] : [];
}

/** All of `adds` or none: a set that would pass `max` is refused. Watches already present do not count. */
export function addWatches(current: Watch[], adds: Watch[], max = MAX_WATCHES): { watches: Watch[]; overflow: boolean } {
  const fresh: Watch[] = [];
  for (const w of adds) if (![...current, ...fresh].some((x) => sameWatch(x, w))) fresh.push(w);
  if (fresh.length === 0) return { watches: current, overflow: false };
  if (current.length + fresh.length > max) return { watches: current, overflow: true };
  return { watches: [...current, ...fresh], overflow: false };
}

/** What a watch is called: its row's name, the place, and the plan code when the row has
 * several. `place` is the provider's word for a place ("location"). A plan on no board is
 * named by its code in capitals, with the city when the board knows the location and the
 * code when it does not. */
function watchNames(w: Watch, board: AvailabilityResponse | undefined, place: string): { name: string; where: string; code: string } {
  const row = board ? findRow(board, w.server_type) : undefined;
  const where = w.location === "*" ? `any ${place}` : board ? placeOf(board, w.location).city : w.location;
  if (!row) return { name: w.server_type.toUpperCase(), where, code: "" };
  return { name: row.name, where, code: row.server_types.length > 1 ? w.server_type : "" };
}

/** One chip: "KS-1 · Frankfurt", "KS-2 · Sydney · 24sk202-syd". */
export function watchLabel(w: Watch, board: AvailabilityResponse | undefined, place: string): string {
  const { name, where, code } = watchNames(w, board, place);
  return `${name} · ${where}${code ? ` · ${code}` : ""}`;
}

/** A chip's remove button: "Stop watching CAX21 in Falkenstein", "Stop watching KS-2 (24sk202-syd) in Sydney". */
export function stopWatchingLabel(w: Watch, board: AvailabilityResponse | undefined, place: string): string {
  const { name, where, code } = watchNames(w, board, place);
  return `Stop watching ${name}${code ? ` (${code})` : ""} in ${where}`;
}
