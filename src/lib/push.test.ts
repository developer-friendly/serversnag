import { describe, expect, it } from "vitest";
import { pushFailure, type PushEnv } from "./push";

const desktop: PushEnv = { supported: true, ios: false, brave: false };

describe("pushFailure", () => {
  it("sends an iPhone browser tab to the Home Screen", () => {
    const e = pushFailure("unsupported", { supported: false, ios: true, brave: false });
    expect(e.reason).toBe("ios_not_installed");
    expect(e.message).toContain("Add to Home Screen");
  });

  it("tells a blocked site from a dismissed prompt", () => {
    expect(pushFailure("denied", desktop).reason).toBe("denied");
    expect(pushFailure("dismissed", desktop).reason).toBe("dismissed");
    expect(pushFailure("denied", desktop).message).not.toBe(pushFailure("dismissed", desktop).message);
  });

  it("names Brave's setting and keeps the browser's error name", () => {
    const abort = new DOMException("Registration failed - push service error", "AbortError");
    const brave = pushFailure("subscribe", { ...desktop, brave: true }, abort);
    expect(brave.reason).toBe("brave_AbortError");
    expect(brave.message).toContain("brave://settings/privacy");
    expect(pushFailure("subscribe", desktop, abort).reason).toBe("subscribe_AbortError");
    expect(pushFailure("subscribe", desktop, "x").reason).toBe("subscribe_unknown");
  });
});
