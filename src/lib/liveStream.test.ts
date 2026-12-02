import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { openLiveStream, type StreamSource } from "./liveStream";

class FakeSource implements StreamSource {
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  listeners = new Map<string, (e: MessageEvent<string>) => void>();
  closed = false;
  addEventListener(name: string, fn: (e: MessageEvent<string>) => void) {
    this.listeners.set(name, fn);
  }
  close() {
    this.closed = true;
    this.readyState = 2;
  }
}

describe("openLiveStream", () => {
  let made: FakeSource[];
  const make = () => {
    const s = new FakeSource();
    made.push(s);
    return s;
  };
  const handlers = () => ({ snapshot: vi.fn(), change: vi.fn(), live: vi.fn() });

  beforeEach(() => {
    made = [];
    vi.useFakeTimers();
  });
  afterEach(() => vi.useRealTimers());

  it("forwards events and reports live on open", () => {
    const h = handlers();
    openLiveStream("u", h, make);
    made[0]?.onopen?.();
    made[0]?.listeners.get("change")?.({ data: "{}" } as MessageEvent<string>);
    expect(h.live).toHaveBeenLastCalledWith(true);
    expect(h.change).toHaveBeenCalledWith("{}");
  });

  it("leaves a transient error to the browser's own retry", () => {
    openLiveStream("u", handlers(), make);
    made[0]?.onerror?.();
    vi.advanceTimersByTime(60_000);
    expect(made).toHaveLength(1);
  });

  it("opens a new stream after the browser gave up (a deploy answered 502)", () => {
    const h = handlers();
    openLiveStream("u", h, make);
    const first = made[0] as FakeSource;
    first.readyState = 2;
    first.onerror?.();
    expect(h.live).toHaveBeenLastCalledWith(false);
    vi.advanceTimersByTime(60_000);
    expect(made).toHaveLength(2);
  });

  it("stops reconnecting once closed", () => {
    const close = openLiveStream("u", handlers(), make);
    const first = made[0] as FakeSource;
    first.readyState = 2;
    first.onerror?.();
    close();
    vi.advanceTimersByTime(60_000);
    expect(made).toHaveLength(1);
    expect(first.closed).toBe(true);
  });
});
