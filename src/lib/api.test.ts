import { describe, expect, it } from "vitest";
import { api, apiError, apiPrefix, isUnauthorized, isUnknownProvider } from "./api";

describe("api", () => {
  it("talks to /api/v1 on the API host", () => {
    expect(apiPrefix.endsWith("/api/v1")).toBe(true);
    expect(apiPrefix.startsWith("http")).toBe(true);
  });
});

describe("apiError", () => {
  it("returns the API's message from a failed request", async () => {
    const failing = api.extend({
      retry: 0,
      fetch: async () =>
        new Response(JSON.stringify({ error: "We couldn't deliver a test message there. Check it and try again.", code: "test_failed" }), {
          status: 422,
          headers: { "Content-Type": "application/json" },
        }),
    });
    const err = await failing.post("subscriptions").json().catch((e: unknown) => e);
    expect(await apiError(err)).toBe("We couldn't deliver a test message there. Check it and try again.");
  });

  it("falls back to a friendly line for anything else", async () => {
    expect(await apiError(new TypeError("Failed to fetch"))).toBe("Something went wrong. Try again in a minute.");
  });
});

describe("isUnauthorized", () => {
  const failWith = (status: number) =>
    api
      .extend({ retry: 0, fetch: async () => new Response(JSON.stringify({ error: "x" }), { status, headers: { "Content-Type": "application/json" } }) })
      .get("subscriptions/me")
      .json()
      .catch((e: unknown) => e);

  it("is true only for a rejected link, never for a limit or an outage", async () => {
    expect(isUnauthorized(await failWith(401))).toBe(true);
    expect(isUnauthorized(await failWith(429))).toBe(false);
    expect(isUnauthorized(await failWith(503))).toBe(false);
    expect(isUnauthorized(new TypeError("Failed to fetch"))).toBe(false);
  });
});

describe("isUnknownProvider", () => {
  // body undefined: the answer has no body at all, as a proxy's bare 404 may.
  const failWith = (status: number, body?: unknown) =>
    api
      .extend({
        retry: 0,
        fetch: async () =>
          new Response(body === undefined ? null : JSON.stringify(body), {
            status,
            headers: body === undefined ? {} : { "Content-Type": "application/json" },
          }),
      })
      .get("availability")
      .json()
      .catch((e: unknown) => e);

  it("is true when the API says it does not track the provider", async () => {
    expect(isUnknownProvider(await failWith(404, { error: "That provider is not tracked here.", code: "unknown_provider" }))).toBe(true);
  });

  it("is false for any other failure, a bare 404 included", async () => {
    expect(isUnknownProvider(await failWith(404))).toBe(false);
    expect(isUnknownProvider(await failWith(404, { error: "Not found.", code: "not_found" }))).toBe(false);
    expect(isUnknownProvider(await failWith(500, { error: "Something went wrong on our side. Try again in a minute.", code: "internal" }))).toBe(false);
    expect(isUnknownProvider(new TypeError("Failed to fetch"))).toBe(false);
  });
});
