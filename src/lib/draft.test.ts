import { describe, expect, it } from "vitest";
import fixture from "../../internal/mcp/testdata/draft-v1.fragment?raw";
import { applyDraft, MAX_FRAGMENT, parseSetupFragment, seedFields } from "./draft";

const b64 = (s: string) => btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
const bytes64 = (b: number[]) => b64(String.fromCharCode(...b));
const hashOf = (o: unknown) => "#setup=" + b64(JSON.stringify(o));
const w = { server_type: "cax21", location: "fsn1", provider: "hetzner" };
const good = { v: 1, channel: "email", target: "you@example.com", watches: [w] };
const reason = (hash: string) => {
  const r = parseSetupFragment(hash);
  return r.kind === "ignored" ? r.reason : r.kind;
};

describe("parseSetupFragment ok", () => {
  it("reads the Go fixture", () => {
    expect(parseSetupFragment("#setup=" + fixture.trim())).toEqual({ kind: "ok", draft: { channel: "email", target: "you@example.com", watches: [w] } });
  });

  it.each(["telegram", "webpush", "email", "ntfy", "discord", "slack", "webhook"])("accepts %s", (channel) => {
    expect(parseSetupFragment(hashOf({ ...good, channel })).kind).toBe("ok");
  });

  it.each(["telegram", "webpush"])("drops the %s target", (channel) => {
    const r = parseSetupFragment(hashOf({ ...good, channel, target: "123" }));
    expect(r.kind === "ok" && r.draft.target).toBe("");
  });

  it("dedupes watches and ignores unknown keys", () => {
    const r = parseSetupFragment(hashOf({ ...good, extra: 1, watches: [{ ...w, x: 1 }, w] }));
    expect(r).toEqual({ kind: "ok", draft: { channel: "email", target: "you@example.com", watches: [w] } });
  });

  it("defaults a missing provider to hetzner", () => {
    const r = parseSetupFragment(hashOf({ ...good, watches: [{ server_type: "cax21", location: "fsn1" }] }));
    expect(r.kind === "ok" && r.draft.watches).toEqual([w]);
  });

  it("takes setup from among other params", () => {
    expect(parseSetupFragment("#a=1&" + hashOf(good).slice(1)).kind).toBe("ok");
  });

  // The Go encoder does not HTML-escape: <, > and & arrive as themselves.
  it.each(["<img src=x onerror=alert(1)>", "javascript:alert(1)", "https://e.example/?a=<b>&c=\"d\""])("keeps %s as text", (target) => {
    const r = parseSetupFragment(hashOf({ ...good, channel: "webhook", target }));
    expect(r.kind === "ok" && r.draft.target).toBe(target);
  });
});

describe("parseSetupFragment rejects", () => {
  it.each(["", "#get-alerts", "#t=abc"])("none for %j", (h) => expect(reason(h)).toBe("none"));

  it("is too_large at 8193 payload chars, malformed at 8192", () => {
    expect(MAX_FRAGMENT).toBe(8192);
    expect(reason("#setup=" + "A".repeat(8193))).toBe("too_large");
    expect(reason("#setup=" + "A".repeat(8192))).toBe("malformed");
  });

  it("accepts a valid draft exactly 8192 chars long", () => {
    const pad = "a".repeat(2048);
    // JSON text length 6144 -> 8192 base64url chars with no padding.
    const watches = Array.from({ length: 50 }, (_, i) => ({ server_type: "t" + i, location: "fsn1", provider: "hetzner" }));
    const base = JSON.stringify({ v: 1, channel: "ntfy", target: pad, watches, z: "" });
    const fill = 6144 - base.length;
    if (fill < 0) throw new Error("fixture too big");
    const json = JSON.stringify({ v: 1, channel: "ntfy", target: pad, watches, z: "x".repeat(fill) });
    expect(json.length).toBe(6144);
    const payload = b64(json);
    expect(payload.length).toBe(8192);
    expect(parseSetupFragment("#setup=" + payload).kind).toBe("ok");
    expect(reason("#setup=" + payload + "A")).toBe("too_large");
  });

  it.each([
    ["bad chars", "#setup=%%%"],
    ["empty payload", "#setup="],
    ["not json", "#setup=" + b64("not json")],
    ["array", "#setup=" + b64("[]")],
    ["null", "#setup=" + b64("null")],
    ["string", "#setup=" + b64('"x"')],
    ["invalid utf-8", "#setup=" + bytes64([0x7b, 0xff, 0xfe, 0x7d])],
    ["padding", "#setup=" + b64(JSON.stringify(good)) + "=="],
    ["standard alphabet", "#setup=" + btoa(JSON.stringify({ ...good, t: "???>>>" })).replace(/=+$/, "")],
    ["newline", "#setup=" + b64(JSON.stringify(good)).slice(0, 8) + "\n" + b64(JSON.stringify(good)).slice(8)],
    ["carriage return", "#setup=" + b64(JSON.stringify(good)) + "\r"],
    ["length 1 mod 4", "#setup=AAAAA"],
    ["numeric target", hashOf({ ...good, target: 5 })],
    ["long target", hashOf({ ...good, target: "a".repeat(2049) })],
    ["empty server_type", hashOf({ ...good, watches: [{ ...w, server_type: "" }] })],
    ["uppercase server_type", hashOf({ ...good, watches: [{ ...w, server_type: "CAX21" }] })],
    ["script location", hashOf({ ...good, watches: [{ ...w, location: "<script>" }] })],
    ["bad provider", hashOf({ ...good, watches: [{ ...w, provider: "Hetzner1" }] })],
    ["watch not object", hashOf({ ...good, watches: ["cax21"] })],
    ["watches not array", hashOf({ ...good, watches: "x" })],
  ])("malformed: %s", (_n, h) => expect(reason(h)).toBe("malformed"));

  it.each([
    ["v 2", { ...good, v: 2 }],
    ["v missing", { channel: "email", watches: [w] }],
    ["v string", { ...good, v: "1" }],
  ])("version: %s", (_n, o) => expect(reason(hashOf(o))).toBe("version"));

  it.each(["sms", "Email", "__proto__", "constructor"])("channel: %s", (channel) => expect(reason(hashOf({ ...good, channel }))).toBe("channel"));

  it("watches: empty and 51", () => {
    expect(reason(hashOf({ ...good, watches: [] }))).toBe("watches");
    const many = Array.from({ length: 51 }, (_, i) => ({ ...w, server_type: "t" + i }));
    expect(reason(hashOf({ ...good, watches: many }))).toBe("watches");
    expect(reason(hashOf({ ...good, watches: many.slice(0, 50) }))).toBe("ok");
  });
});

describe("seedFields", () => {
  const empty = { email: "", url: "", ntfyServer: "", ntfyTopic: "" };
  it("splits an ntfy URL at the last slash", () => {
    expect(seedFields("ntfy", "https://ntfy.example.com/topic-1")).toEqual({ ...empty, ntfyServer: "https://ntfy.example.com", ntfyTopic: "topic-1" });
  });
  it.each(["", "topic", "/topic", "https://x/"])("ntfy %j is unparsable", (t) => expect(seedFields("ntfy", t)).toEqual(empty));
  it("email fills email", () => expect(seedFields("email", "a@b.co")).toEqual({ ...empty, email: "a@b.co" }));
  it.each(["discord", "slack", "webhook"])("%s fills url", (c) => expect(seedFields(c, "https://h/x")).toEqual({ ...empty, url: "https://h/x" }));
  it("telegram is empty", () => expect(seedFields("telegram", "")).toEqual(empty));
});

describe("provider", () => {
  it("keeps the provider a draft names: the form decides whether it is its own", () => {
    const ovh = { server_type: "24sk102", location: "gra", provider: "ovh" };
    const r = parseSetupFragment(hashOf({ ...good, watches: [ovh] }));
    expect(r.kind === "ok" && r.draft.watches).toEqual([ovh]);
  });
  it("ignores a provider that is not an id", () => {
    expect(reason(hashOf({ ...good, watches: [{ ...w, provider: "OVH/../" }] }))).toBe("malformed");
  });
});

describe("applyDraft", () => {
  const draft = { channel: "email", target: "you@example.com", watches: [w] };

  it("applies a draft whose channel is offered", () => {
    expect(applyDraft(draft, ["telegram", "email"])).toEqual({ applied: draft });
  });

  it("gives a notice when the channel is not offered", () => {
    const r = applyDraft(draft, ["telegram"]);
    expect(r).toEqual({ notice: "That alert type isn't available here, so the form is empty." });
  });

  it("gives a notice when nothing is offered", () => {
    expect("notice" in applyDraft(draft, [])).toBe(true);
  });
});
