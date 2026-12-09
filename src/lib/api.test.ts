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
  const failWith = (status: number) =>
    api
      .extend({ retry: 0, fetch: async () => new Response(JSON.stringify({ error: "x" }), { status, headers: { "Content-Type": "application/json" } }) })
      .get("availability")
      .json()
      .catch((e: unknown) => e);

  it("is true only when the API answers 404", async () => {
    expect(isUnknownProvider(await failWith(404))).toBe(true);
    expect(isUnknownProvider(await failWith(401))).toBe(false);
    expect(isUnknownProvider(await failWith(500))).toBe(false);
    expect(isUnknownProvider(new Error("boom"))).toBe(false);
  });
});
