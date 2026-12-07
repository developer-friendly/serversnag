import { afterEach, describe, expect, it, vi } from "vitest";
import { registerTools, tools, type Tool } from "./webmcp";

afterEach(() => vi.unstubAllGlobals());

describe("registerTools", () => {
  it("registers every tool as read-only", async () => {
    const registered: Tool[] = [];
    vi.stubGlobal("document", { modelContext: { registerTool: async (t: Tool) => void registered.push(t) } });
    await registerTools();
    expect(registered.map((t) => t.name)).toEqual(["get_availability", "get_server_type"]);
    expect(registered.every((t) => t.annotations.readOnlyHint)).toBe(true);
  });

  it("falls back to navigator.modelContext and survives a refusal", async () => {
    const registerTool = vi.fn(() => Promise.reject(new DOMException("denied", "NotAllowedError")));
    vi.stubGlobal("document", {});
    vi.stubGlobal("navigator", { modelContext: { registerTool } });
    await expect(registerTools()).resolves.toBeUndefined();
    expect(registerTool).toHaveBeenCalledTimes(2);
  });

  it("does nothing without WebMCP", async () => {
    vi.stubGlobal("document", {});
    vi.stubGlobal("navigator", {});
    await expect(registerTools()).resolves.toBeUndefined();
  });
});

describe("descriptions", () => {
  it("tell agents what stale means", () => {
    for (const t of tools) expect(t.description).toContain("stale");
  });
});

describe("get_server_type", () => {
  it("asks the API for the lowercased type and provider", async () => {
    const urls: string[] = [];
    vi.stubGlobal("fetch", async (req: Request) => {
      urls.push(req.url);
      return new Response("{}", { headers: { "Content-Type": "application/json" } });
    });
    await tools[1]!.execute({ name: "CAX21", provider: "ovh" });
    expect(urls).toHaveLength(1);
    expect(urls[0]).toMatch(/\/api\/v1\/server-types\/cax21\?provider=ovh$/);
  });
});
