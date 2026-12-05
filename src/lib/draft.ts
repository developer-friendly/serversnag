import type { Watch } from "./types";
import { MAX_WATCHES } from "./alertSetup";

export const SETUP_PARAM = "setup";
// Caps the base64url payload after "setup=", like the Go decoder.
export const MAX_FRAGMENT = 8192;
export const CHANNELS = ["telegram", "webpush", "email", "ntfy", "discord", "slack", "webhook"] as const;

const MAX_TARGET = 2048;
const nameRe = /^[a-z0-9*-]{1,64}$/;
const providerRe = /^[a-z]{1,16}$/;
// Unpadded base64url only: no "=", "+", "/", CR or LF.
const base64urlRe = /^[A-Za-z0-9_-]*$/;

export interface SetupDraft {
  channel: string;
  target: string;
  watches: Watch[];
}

export type DraftIgnored = "too_large" | "malformed" | "version" | "channel" | "watches";
export type DraftResult = { kind: "none" } | { kind: "ok"; draft: SetupDraft } | { kind: "ignored"; reason: DraftIgnored };

const ignored = (reason: DraftIgnored): DraftResult => ({ kind: "ignored", reason });

function payloadOf(hash: string): string | null {
  for (const part of hash.replace(/^#/, "").split("&")) {
    if (part.startsWith(SETUP_PARAM + "=")) return part.slice(SETUP_PARAM.length + 1);
  }
  return null;
}

function decodeJSON(payload: string): unknown {
  if (!base64urlRe.test(payload) || payload.length % 4 === 1) throw new Error("base64");
  const std = payload.replace(/-/g, "+").replace(/_/g, "/");
  const bin = atob(std + "=".repeat((4 - (std.length % 4)) % 4));
  const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
  return JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes));
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

function parseWatch(v: unknown): Watch | null {
  if (!isObject(v)) return null;
  const { server_type, location, provider = "hetzner" } = v;
  // prepare_alert only emits Hetzner drafts: a link for anything else is not ours.
  if (provider !== "hetzner") return null;
  if (typeof server_type !== "string" || !nameRe.test(server_type)) return null;
  if (typeof location !== "string" || !nameRe.test(location)) return null;
  if (typeof provider !== "string" || !providerRe.test(provider)) return null;
  return { server_type, location, provider };
}

// parseSetupFragment reads a setup draft from the location hash. It never
// throws: the fragment is attacker-controlled, so anything off is ignored.
export function parseSetupFragment(hash: string): DraftResult {
  const payload = payloadOf(hash);
  if (payload === null) return { kind: "none" };
  if (payload.length > MAX_FRAGMENT) return ignored("too_large");
  let raw: unknown;
  try {
    raw = decodeJSON(payload);
  } catch {
    return ignored("malformed");
  }
  if (!isObject(raw)) return ignored("malformed");
  if (raw.v !== 1) return ignored("version");
  const { channel, target = "", watches } = raw;
  if (typeof channel !== "string" || !(CHANNELS as readonly string[]).includes(channel)) return ignored("channel");
  if (typeof target !== "string" || target.length > MAX_TARGET) return ignored("malformed");
  if (!Array.isArray(watches)) return ignored("malformed");
  const seen = new Set<string>();
  const out: Watch[] = [];
  for (const item of watches) {
    const w = parseWatch(item);
    if (!w) return ignored("malformed");
    const key = `${w.provider}/${w.server_type}/${w.location}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(w);
  }
  if (out.length === 0 || out.length > MAX_WATCHES) return ignored("watches");
  // Telegram and web push targets are made on the site, never taken from a link.
  const keep = channel !== "telegram" && channel !== "webpush";
  return { kind: "ok", draft: { channel, target: keep ? target : "", watches: out } };
}

// seedFields maps a draft target onto the form field its channel owns.
export function seedFields(channel: string, target: string): { email: string; url: string; ntfyServer: string; ntfyTopic: string } {
  const out = { email: "", url: "", ntfyServer: "", ntfyTopic: "" };
  if (channel === "email") out.email = target;
  else if (channel === "discord" || channel === "slack" || channel === "webhook") out.url = target;
  else if (channel === "ntfy") {
    const i = target.lastIndexOf("/");
    if (i > 0 && i < target.length - 1) {
      out.ntfyServer = target.slice(0, i);
      out.ntfyTopic = target.slice(i + 1);
    }
  }
  return out;
}

const NOT_OFFERED = "That alert type isn't available here, so the form is empty.";

// applyDraft decides whether this instance can take a draft's channel.
export function applyDraft(draft: SetupDraft, offered: readonly string[]): { applied: SetupDraft } | { notice: string } {
  return offered.includes(draft.channel) ? { applied: draft } : { notice: NOT_OFFERED };
}
