// WebMCP: read-only tools an agent in the browser can call. The API lives on
// document.modelContext (navigator.modelContext in older Chrome builds); a
// browser without it gets nothing.
import { api } from "./api";
import type { AvailabilityResponse, ServerTypeResponse } from "./types";

type Input = Record<string, unknown>;

export interface Tool {
  name: string;
  description: string;
  inputSchema: object;
  annotations: { readOnlyHint: boolean };
  execute: (input: Input) => Promise<unknown>;
}

interface ModelContext {
  registerTool(tool: Tool): unknown;
}

const provider = { type: "string", description: "hetzner (the default) or ovh" };
const staleNote = " When stale is true, Hetzner has not answered for a while: availability is unknown.";
const searchParams = (input: Input) => (typeof input.provider === "string" ? { provider: input.provider } : {});

export const tools: Tool[] = [
  {
    name: "get_availability",
    description:
      "Live Hetzner Cloud availability: every server type and location, whether Hetzner reports it orderable now, its monthly price and where to order it." + staleNote,
    inputSchema: { type: "object", properties: { provider } },
    annotations: { readOnlyHint: true },
    execute: (input) => api.get("availability", { searchParams: searchParams(input) }).json<AvailabilityResponse>(),
  },
  {
    name: "get_server_type",
    description:
      "One server type, such as cax21: whether Hetzner reports it orderable in each location now, and how often it became orderable in the last 30 days." + staleNote,
    inputSchema: {
      type: "object",
      properties: { name: { type: "string", pattern: "^[a-z0-9-]+$" }, provider },
      required: ["name"],
    },
    annotations: { readOnlyHint: true },
    execute: (input) =>
      api
        .get(`server-types/${encodeURIComponent(String(input.name).toLowerCase())}`, { searchParams: searchParams(input) })
        .json<ServerTypeResponse>(),
  },
];

/** registerTools offers the tools for the page's lifetime, so no AbortSignal. */
export async function registerTools(): Promise<void> {
  const g = globalThis as { document?: { modelContext?: ModelContext }; navigator?: { modelContext?: ModelContext } };
  const mc = g.document?.modelContext ?? g.navigator?.modelContext;
  if (!mc) return;
  // A denied "tools" permission rejects: the page carries on without them.
  await Promise.allSettled(tools.map(async (t) => mc.registerTool(t)));
}
