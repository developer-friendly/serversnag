// Mirrors internal/api/types.go. Keep the two in step.
export interface VerdictBody {
  headline: string;
  detail: string;
}

export interface LocationBody {
  name: string;
  city: string;
  country: string;
}

export interface ServerTypeBody {
  name: string;
  description: string;
  cores: number;
  memory_gb: number;
  disk_gb: number;
  architecture: string;
  cpu_type: string;
  category: string;
  /** The provider that sells it. Absent from an API older than the field. */
  provider?: string;
}

/** What a cell is, decided by the API: the site draws it as is. */
export type CellState =
  | "in_stock"
  | "low"
  | "unconfirmed"
  | "later"
  | "unknown"
  | "sold_out";

export interface CellBody {
  server_type: string;
  location: string;
  available: boolean;
  changed_at: string;
  last_available_at: string | null;
  price_monthly: string;
  /** The price as a person reads it, "€5.99/mo"; empty when there is none. Absent from an API older than the field. */
  price_label?: string;
  provider?: string;
  /** available, low, unavailable or unknown; absent when the provider states none. */
  stock?: string;
  /** The provider's wording when delivery is not immediate, e.g. "24H". */
  lead_time?: string;
  /** Where to order this type in this location. */
  order_url?: string;
  /** A one-line way to order from a terminal; absent when the provider has none. */
  command?: string;
  /** Absent from an API older than the field. */
  state?: CellState;
}

/** One server as a person reads the board: the plan codes sold under one name. */
export interface RowBody {
  name: string;
  specs: string;
  /** "€20.90", "from €67.64", or empty when the row has no price to show. */
  price: string;
  orderable: boolean;
  /** The row's plan codes, ascending. */
  server_types: string[];
}

/** One range of the board; a provider without ranges has one group, unnamed. */
export interface GroupBody {
  id: string;
  name: string;
  summary: string;
  priced: boolean;
  /** Codes of the locations where any row of the group has a cell, in board order. */
  locations: string[];
  rows: RowBody[];
}

export interface AvailabilityResponse {
  checked_at: string;
  // True when the provider has not answered for a while: availability is
  // unknown and cells show what it last reported. Absent from older APIs.
  stale?: boolean;
  verdict: VerdictBody;
  locations: LocationBody[];
  server_types: ServerTypeBody[];
  cells: CellBody[];
  provider?: string;
  // The keys below are absent from an API older than they are.
  /** The provider as a sentence names it ("OVHcloud"). */
  provider_name?: string;
  /** The text of the button that opens a cell's order URL. */
  order_label?: string;
  /** Qualifies the prices; empty when there is nothing to add. */
  price_note?: string;
  /** Says what an alert means for the provider; empty when there is nothing to add. */
  alert_note?: string;
  groups?: GroupBody[];
}

export interface ProviderBody {
  id: string;
  name: string;
  checked_at: string;
  server_types: number;
}

export interface ProvidersResponse {
  providers: ProviderBody[];
}

export interface LocationStats {
  location: string;
  times_orderable: number;
  median_window_minutes: number;
}

export interface ServerTypeResponse {
  server_type: ServerTypeBody;
  cells: CellBody[];
  stats: LocationStats[];
  checked_at?: string;
  stale?: boolean;
}

export interface MetaResponse {
  channels: string[];
  vapid_public_key: string;
  telegram_bot: string;
}

export interface Watch {
  server_type: string;
  location: string;
  /** Left out, the watch is Hetzner's. The API always answers with it. */
  provider?: string;
}

export interface CreateRequest {
  channel: string;
  target: string;
  watches: Watch[];
  altcha: string;
}

export interface CreateResponse {
  id: string;
  status: string;
  next: { kind: "check_email" | "open_url" | "done"; url: string };
  manage_url: string;
  webhook_secret: string;
}
