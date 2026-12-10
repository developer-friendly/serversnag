// What the MCP docs page states about the server. mcpDocs.test.ts pins these
// to the Go source so the page cannot drift from it.

export const MCP_MAX_CELLS = 300;

export const mcpTools: readonly { name: string; answers: string }[] = [
  {
    name: "get_availability",
    answers:
      "Which server types can be ordered right now, and where. It can narrow by provider, location or server type.",
  },
  {
    name: "get_server_type",
    answers: "One server type: its specs, every location, and how often it came back in the last 30 days.",
  },
  { name: "list_providers", answers: "The providers ServerSnag tracks." },
  {
    name: "prepare_alert",
    answers: "Prepares an alert and gives you a link to turn it on. Hetzner only for now.",
  },
];
