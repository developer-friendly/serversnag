import { describe, expect, it, vi } from "vitest";
import { trackAltcha, type AltchaLike } from "./altcha";

function widget(state = "unverified") {
  const verify = vi.fn(async () => ({ payload: "fresh" }));
  const w = Object.assign(new EventTarget(), { getState: () => state, verify }) satisfies AltchaLike;
  const emit = (name: string, detail: object) => w.dispatchEvent(new CustomEvent(name, { detail }));
  return { w, emit, setState: (s: string) => (state = s) };
}

describe("trackAltcha", () => {
  it("uses the payload the widget already verified", async () => {
    const { w, emit } = widget();
    const proof = trackAltcha(w);
    emit("statechange", { state: "verified", payload: "solved" });
    expect(await proof()).toBe("solved");
    expect(w.verify).not.toHaveBeenCalled();
  });

  it("waits for a solve already running instead of starting another", async () => {
    const { w, emit } = widget("verifying");
    const proof = trackAltcha(w);
    const pending = proof();
    emit("verified", { payload: "late" });
    expect(await pending).toBe("late");
    expect(w.verify).not.toHaveBeenCalled();
  });

  it("solves again after a reset", async () => {
    const { w, emit } = widget();
    const proof = trackAltcha(w);
    emit("statechange", { state: "verified", payload: "used" });
    emit("statechange", { state: "unverified" });
    expect(await proof()).toBe("fresh");
  });
});
