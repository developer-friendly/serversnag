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

export interface CellBody {
  server_type: string;
  location: string;
  available: boolean;
  changed_at: string;
  last_available_at: string | null;
  price_monthly: string;
  provider?: string;
  /** available, low, unavailable or unknown; absent when the provider states none. */
  stock?: string;
  /** The provider's wording when delivery is not immediate, e.g. "24H". */
  lead_time?: string;
  /** Where to order this type in this location. */
  order_url?: string;
  /** A one-line way to order from a terminal; absent when the provider has none. */
  command?: string;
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
