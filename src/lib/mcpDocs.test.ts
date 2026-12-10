import { describe, expect, it } from "vitest";
import subscribe from "../../internal/api/subscribe.go?raw";
import tools from "../../internal/mcp/tools.go?raw";
import { MAX_WATCHES } from "./alertSetup";
import { MCP_MAX_CELLS, mcpTools } from "./mcpDocs";

describe("mcpDocs", () => {
  it("lists exactly the tools the server registers", () => {
    const registered = [...tools.matchAll(/^\ttool\w+\s*=\s*"([^"]+)"/gm)].map((m) => m[1]);
    expect(registered).toHaveLength(4);
    expect(mcpTools.map((t) => t.name)).toEqual(registered);
  });
  it("states the server's limits", () => {
    expect(tools).toMatch(new RegExp(`MaxAvailabilityCells = ${MCP_MAX_CELLS}\\b`));
    expect(subscribe).toMatch(new RegExp(`MaxWatches = ${MAX_WATCHES}\\b`));
  });
});
