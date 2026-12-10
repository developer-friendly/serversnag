import { describe, expect, it } from "vitest";
import { site } from "~/shared/site";
import providerGo from "../../internal/provider/provider.go?raw";
import { pollInterval, providersOf, providerById, providerOf, providerQuery, providerTabs } from "./providers";

describe("providers", () => {
  it("lists Hetzner first and makes it the default", () => {
    expect(site.defaultProvider).toBe("hetzner");
    expect(site.providers.map((p) => p.id)).toEqual(["hetzner", "ovh"]);
    expect(providerById("ovh")?.label).toBe("OVHcloud");
    expect(providerById("nope")).toBeUndefined();
  });

  // The MCP server builds setup links from this rule alone (SetupURL in internal/mcp/draft.go),
  // so every provider the backend knows needs its page here: only a page's form takes the link's
  // draft out of the address bar.
  it("serves the default provider at the root and every other one at /<id>/", () => {
    for (const p of site.providers) expect(p.path).toBe(p.id === site.defaultProvider ? "/" : `/${p.id}/`);
    const backend = [...providerGo.matchAll(/^\t\w+\s+ID = "([a-z]+)"$/gm)].map((m) => m[1]);
    expect(backend.length).toBeGreaterThan(1);
    expect(site.providers.map((p) => p.id).sort()).toEqual(backend.sort());
  });

  it("reads a watch without a provider as the default provider's", () => {
    expect(providerOf({ server_type: "a", location: "b" })).toBe("hetzner");
    expect(providerOf({ server_type: "a", location: "b", provider: "ovh" })).toBe("ovh");
  });

  it("sends no provider parameter for the default provider", () => {
    expect(providerQuery("hetzner")).toBeUndefined();
    expect(providerQuery("ovh")).toEqual({ provider: "ovh" });
  });
});

describe("providersOf", () => {
  it("lists each provider of the watches once, in first-seen order, then the picked one", () => {
    const ws = [
      { provider: "ovh", server_type: "a", location: "x" },
      { server_type: "b", location: "y" },
      { provider: "ovh", server_type: "c", location: "z" },
    ];
    expect(providersOf(ws, "hetzner")).toEqual(["ovh", "hetzner"]);
    expect(providersOf(ws, "ovh")).toEqual(["ovh", "hetzner"]);
    expect(providersOf([], "ovh")).toEqual(["ovh"]);
  });
});

describe("providerTabs", () => {
  it("marks only the current provider, in list order", () => {
    const tabs = providerTabs(site.providers, "ovh");
    expect(tabs.map((t) => [t.id, t.label, t.path, t.current])).toEqual([
      ["hetzner", "Hetzner Cloud", "/", false],
      ["ovh", "OVHcloud", "/ovh/", true],
    ]);
  });

  it("is empty for one provider or no current one", () => {
    expect(providerTabs(site.providers.slice(0, 1), "hetzner")).toEqual([]);
    expect(providerTabs(site.providers, undefined)).toEqual([]);
  });
});

describe("pollInterval", () => {
  it("stops polling an untracked provider", () => {
    expect(pollInterval(true, true)).toBe(false);
    expect(pollInterval(false, true)).toBe(false);
  });

  it("polls slowly while live and faster while the stream is down", () => {
    expect(pollInterval(true, false)).toBe(60_000);
    expect(pollInterval(false, false)).toBe(30_000);
  });
});
