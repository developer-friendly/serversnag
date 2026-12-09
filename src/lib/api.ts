// The only HTTP client in the app. ESLint forbids fetch() and direct ky imports.
import ky, { isHTTPError } from "ky";
import { site } from "~/shared/site";
import { providerQuery } from "./providers";
import type { AvailabilityResponse } from "./types";

export const apiPrefix = `${site.apiBaseUrl.replace(/\/$/, "")}/api/v1`;

export const api = ky.create({
  prefix: apiPrefix,
  timeout: 10_000,
  retry: { limit: 2, methods: ["get"], statusCodes: [408, 502, 503, 504] },
});

/** apiError reads the API's user-facing message from a failed request. ky 2
 * consumes the body into `data`, so `response.json()` would throw here. */
export async function apiError(err: unknown): Promise<string> {
  if (isHTTPError(err)) {
    const data = err.data as { error?: unknown } | undefined;
    if (typeof data?.error === "string" && data.error) return data.error;
  }
  return "Something went wrong. Try again in a minute.";
}

/** isUnauthorized is true when the API rejected the token itself (401), as
 * opposed to a rate limit, an outage or a dropped connection. */
export function isUnauthorized(err: unknown): boolean {
  return isHTTPError(err) && err.response.status === 401;
}

/** isUnknownProvider is true when the API says it does not track the provider asked
 * for: a 404 whose body carries the code `unknown_provider`. Any other 404, from a
 * proxy or a wrong address, is an outage like the rest. */
export function isUnknownProvider(err: unknown): boolean {
  return isHTTPError(err) && err.response.status === 404 && (err.data as { code?: unknown } | undefined)?.code === "unknown_provider";
}

/** fetchBoard loads one provider's board. The default provider's request carries
 * no `provider` parameter, as before providers existed. */
export const fetchBoard = (provider: string) =>
  api.get("availability", { searchParams: providerQuery(provider) }).json<AvailabilityResponse>();
