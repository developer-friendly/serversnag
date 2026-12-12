import { describe, expect, it } from "vitest";
import { analyticsEnabled, scrubEvent, scrubUrl } from "./analytics";

describe("scrubUrl", () => {
  it.each([
    ["https://serversnag.com/manage/#t=secret", "https://serversnag.com/manage/"],
    ["https://serversnag.com/unsubscribe/?t=secret#x", "https://serversnag.com/unsubscribe/"],
    ["https://serversnag.com/types/cax21/", "https://serversnag.com/types/cax21/"],
  ])("%s → %s", (input, want) => {
    expect(scrubUrl(input)).toBe(want);
  });
});

describe("scrubEvent", () => {
  it("strips tokens from every URL-valued property and leaves the rest", () => {
    const out = scrubEvent({
      event: "$pageview",
      properties: { $current_url: "https://serversnag.com/confirm/#t=tok", $referrer: "https://example.com/?q=1", channel: "email" },
      $set_once: { $initial_current_url: "https://serversnag.com/manage/#t=tok" },
    });
    expect(out?.properties).toEqual({ $current_url: "https://serversnag.com/confirm/", $referrer: "https://example.com/", channel: "email" });
    expect(out?.$set_once).toEqual({ $initial_current_url: "https://serversnag.com/manage/" });
  });
});

describe("analyticsEnabled", () => {
  it("runs only on the production site and only with a project key", () => {
    const url = "https://serversnag.com";
    expect(analyticsEnabled("serversnag.com", "phc_x", url)).toBe(true);
    expect(analyticsEnabled("localhost", "phc_x", url)).toBe(false);
    expect(analyticsEnabled("serversnag.com", "", url)).toBe(false);
    // A build that was not told its site reports nothing, whatever serves it.
    expect(analyticsEnabled("serversnag.com", "phc_x", "")).toBe(false);
  });
});
