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
}

export interface CellBody {
  server_type: string;
  location: string;
  available: boolean;
  changed_at: string;
  last_available_at: string | null;
  price_monthly: string;
}

export interface AvailabilityResponse {
  checked_at: string;
  verdict: VerdictBody;
  locations: LocationBody[];
  server_types: ServerTypeBody[];
  cells: CellBody[];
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
}

export interface MetaResponse {
  channels: string[];
  vapid_public_key: string;
  telegram_bot: string;
}

export interface Watch {
  server_type: string;
  location: string;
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
