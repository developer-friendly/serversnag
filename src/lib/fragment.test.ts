import { afterEach, describe, expect, it, vi } from "vitest";
import { readFragmentToken, takeSetupDraft } from "./fragment";

describe("readFragmentToken", () => {
  it.each([
    ["#t=abc", "abc"],
    ["#t=a.b_c-d", "a.b_c-d"],
    ["#x=1", null],
    ["#t=", null],
    ["", null],
  ])("%s → %s", (hash, want) => {
    expect(readFragmentToken(hash)).toBe(want);
  });
});

describe("takeSetupDraft", () => {
  const loc = { hash: "", pathname: "/", search: "" };
  const replaceState = vi.fn((_s: unknown, _t: string, url: string) => {
    loc.hash = url.includes("#") ? url.slice(url.indexOf("#")) : "";
  });
  const at = (hash: string) => {
    loc.hash = hash;
    replaceState.mockClear();
    vi.stubGlobal("location", loc);
    vi.stubGlobal("history", { state: null, replaceState });
  };
  afterEach(() => vi.unstubAllGlobals());

  const b64 = (o: unknown) => btoa(JSON.stringify(o)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const draft = { v: 1, channel: "email", target: "you@example.com", watches: [{ server_type: "cax21", location: "fsn1", provider: "hetzner" }] };

  it("reads a valid draft and clears the fragment", () => {
    at("#setup=" + b64(draft));
    expect(takeSetupDraft().kind).toBe("ok");
    expect(loc.hash).toBe("");
  });

  it("ignores garbage and still clears the fragment", () => {
    at("#setup=%%%");
    expect(takeSetupDraft()).toEqual({ kind: "ignored", reason: "malformed" });
    expect(loc.hash).toBe("");
  });

  it("leaves other fragments alone", () => {
    at("#get-alerts");
    expect(takeSetupDraft()).toEqual({ kind: "none" });
    expect(replaceState).not.toHaveBeenCalled();
    expect(loc.hash).toBe("#get-alerts");
  });
});
