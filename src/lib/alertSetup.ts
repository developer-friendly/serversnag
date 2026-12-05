import type { CreateResponse, Watch } from "./types";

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

const same = (a: Watch, b: Watch) => a.server_type === b.server_type && a.location === b.location;

// toggleWatch adds a pair or removes it; it refuses to grow past max.
export function toggleWatch(watches: Watch[], w: Watch, max = MAX_WATCHES): Watch[] {
  if (watches.some((x) => same(x, w))) return watches.filter((x) => !same(x, w));
  return watches.length >= max ? watches : [...watches, w];
}
