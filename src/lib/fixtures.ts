// Boards shaped like the API's JSON (design "New keys"), for unit tests only:
// no page or component imports this file.
import type { AvailabilityResponse, CellBody, RowBody } from "./types";

export const checkedAt = "2026-12-09T12:00:00.000Z";
const iso = (minutesAgo: number) => new Date(Date.parse(checkedAt) - minutesAgo * 60_000).toISOString();

// The label the API would send for a euro price: fixtures only, the site never formats one.
const label = (price: string) => (Number(price) > 0 ? `€${Number(price).toFixed(2)}/mo` : "");

const cell = (over: Partial<CellBody> & Pick<CellBody, "server_type" | "location" | "available">): CellBody => ({
  changed_at: iso(5),
  last_available_at: null,
  price_monthly: "0",
  price_label: label(over.price_monthly ?? "0"),
  ...over,
});

const row = (name: string, specs: string, price: string, orderable: boolean, ...server_types: string[]): RowBody => ({
  name,
  specs,
  price,
  orderable,
  server_types,
});

/** Hetzner: one unnamed, priced group, rows in the API's order (Arm64 first); CAX21 costs more in Nuremberg. */
export function hetznerBoard(): AvailabilityResponse {
  const arm = { architecture: "arm", cpu_type: "shared", category: "cost_optimized", description: "" };
  return {
    checked_at: checkedAt,
    provider: "hetzner",
    provider_name: "Hetzner",
    order_label: "Create in Hetzner Console",
    price_note: "The price excludes VAT.",
    alert_note: "",
    verdict: { headline: "1 of 2 server types is orderable right now.", detail: "Checked 20s ago." },
    locations: [
      { name: "fsn1", city: "Falkenstein", country: "DE" },
      { name: "nbg1", city: "Nuremberg", country: "DE" },
    ],
    server_types: [
      { name: "cax11", cores: 2, memory_gb: 4, disk_gb: 40, ...arm },
      { name: "cax21", cores: 4, memory_gb: 8, disk_gb: 80, ...arm },
    ],
    cells: [
      cell({
        server_type: "cax11",
        location: "fsn1",
        available: true,
        state: "in_stock",
        last_available_at: iso(0),
        price_monthly: "3.79",
        order_url: "https://console.hetzner.com/create/server?type=cax11&location=fsn1",
        command: "hcloud server create --type cax11 --location fsn1 --image debian-13 --name snagged",
      }),
      cell({ server_type: "cax21", location: "fsn1", available: false, state: "sold_out", price_monthly: "6.49" }),
      cell({ server_type: "cax21", location: "nbg1", available: false, state: "sold_out", last_available_at: iso(120), price_monthly: "7.49" }),
    ],
    groups: [
      {
        id: "",
        name: "",
        summary: "",
        priced: true,
        locations: ["fsn1", "nbg1"],
        rows: [
          row("CAX11", "2 vCPU Arm64 · 4 GB RAM · 40 GB disk", "€3.79", true, "cax11"),
          row("CAX21", "4 vCPU Arm64 · 8 GB RAM · 80 GB disk", "from €6.49", false, "cax21"),
        ],
      },
    ],
  };
}

/** OVHcloud: two named, priced groups; every state a cell can have. */
export function ovhBoard(): AvailabilityResponse {
  const ks = { architecture: "x86", cpu_type: "", category: "kimsufi", provider: "ovh" };
  const cells: CellBody[] = [
    cell({ server_type: "24sk102", location: "fra", available: true, state: "in_stock", last_available_at: iso(0), price_monthly: "20.90", provider: "ovh" }),
    cell({ server_type: "24sk102", location: "gra", available: true, state: "low", stock: "low", last_available_at: iso(0), price_monthly: "20.90", provider: "ovh" }),
    cell({ server_type: "24sk102", location: "rbx", available: true, state: "unconfirmed", stock: "unknown", last_available_at: iso(5), price_monthly: "20.90", provider: "ovh" }),
    cell({ server_type: "24sk202", location: "fra", available: false, state: "later", lead_time: "72H", price_monthly: "29.90", provider: "ovh" }),
    cell({ server_type: "24sk203", location: "fra", available: false, state: "later", lead_time: "72H", price_monthly: "32.90", provider: "ovh" }),
    cell({ server_type: "24sk202", location: "gra", available: false, state: "unknown", stock: "unknown", price_monthly: "29.90", provider: "ovh" }),
    cell({ server_type: "24ska01", location: "fra", available: false, state: "sold_out", last_available_at: iso(420), price_monthly: "67.64", provider: "ovh" }),
  ];
  return {
    checked_at: checkedAt,
    provider: "ovh",
    provider_name: "OVHcloud",
    order_label: "Order at OVHcloud",
    price_note: "The price includes Irish VAT. OVHcloud's one-off setup fee is not shown.",
    alert_note:
      "An alert means OVHcloud reports the advertised configuration deliverable within 24 hours.",
    verdict: { headline: "1 of 3 servers is orderable right now.", detail: "OVHcloud reports 1 of 3 servers orderable somewhere. Checked 20s ago." },
    locations: [
      { name: "fra", city: "Frankfurt", country: "DE" },
      { name: "gra", city: "Gravelines", country: "FR" },
      { name: "rbx", city: "Roubaix", country: "FR" },
    ],
    server_types: [
      { name: "24sk102", description: "KS-1", cores: 4, memory_gb: 32, disk_gb: 4000, ...ks },
      { name: "24sk202", description: "KS-2", cores: 8, memory_gb: 32, disk_gb: 1000, ...ks },
      { name: "24sk203", description: "KS-2", cores: 8, memory_gb: 32, disk_gb: 1000, ...ks },
      { name: "24ska01", description: "RISE-1", cores: 8, memory_gb: 64, disk_gb: 1000, ...ks },
    ],
    cells,
    groups: [
      {
        id: "kimsufi",
        name: "Kimsufi",
        summary: "2 servers · 1 orderable",
        priced: true,
        locations: ["fra", "gra", "rbx"],
        rows: [
          row("KS-1", "Intel Xeon-D 1520 · 4 cores · 32 GB RAM · 4 TB disk", "€20.90", true, "24sk102"),
          row("KS-2", "Intel Xeon-E 2386G · 8 cores · 32 GB RAM · 1 TB disk", "from €29.90", false, "24sk202", "24sk203"),
        ],
      },
      {
        id: "rise",
        name: "Rise",
        summary: "1 server · 0 orderable",
        priced: true,
        locations: ["fra"],
        rows: [row("RISE-1", "AMD Ryzen 7 · 8 cores · 64 GB RAM · 1 TB disk", "€67.64", false, "24ska01")],
      },
    ],
  };
}

/** The same board when the provider stopped answering: available cells read
 * `unconfirmed`, no row is orderable, and the flag is set. */
export function staleBoard(board: AvailabilityResponse): AvailabilityResponse {
  return {
    ...board,
    stale: true,
    cells: board.cells.map((c) => (c.available ? { ...c, state: "unconfirmed" as const } : c)),
    groups: board.groups?.map((g) => ({ ...g, rows: g.rows.map((r) => ({ ...r, orderable: false })) })),
  };
}
