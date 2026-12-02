// The slice of EventSource the board uses, so tests can drive it.
export interface StreamSource {
  readyState: number;
  onopen: (() => void) | null;
  onerror: (() => void) | null;
  addEventListener(name: string, fn: (e: MessageEvent<string>) => void): void;
  close(): void;
}

export interface StreamHandlers {
  snapshot(data: string): void;
  change(data: string): void;
  live(on: boolean): void;
}

const CLOSED = 2; // EventSource.CLOSED

// openLiveStream follows the SSE stream and returns a function that ends it.
// The browser retries a dropped connection itself, but gives up for good when
// a retry gets a non-200 answer, which every deploy produces (the proxy's 502
// while the process restarts). Then this opens a new stream, backing off with
// jitter so open tabs do not all return in the same second.
export function openLiveStream(
  url: string,
  h: StreamHandlers,
  make: (url: string) => StreamSource = (u) => new EventSource(u) as unknown as StreamSource,
): () => void {
  let source: StreamSource | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let attempt = 0;
  let stopped = false;

  const connect = () => {
    const s = make(url);
    source = s;
    s.onopen = () => {
      attempt = 0;
      h.live(true);
    };
    s.onerror = () => {
      h.live(false);
      if (s.readyState !== CLOSED || stopped) return;
      const wait = Math.min(30_000, 1_000 * 2 ** attempt) + Math.random() * 1_000;
      attempt++;
      timer = setTimeout(connect, wait);
    };
    s.addEventListener("snapshot", (e) => h.snapshot(e.data));
    s.addEventListener("change", (e) => h.change(e.data));
  };
  connect();

  return () => {
    stopped = true;
    clearTimeout(timer);
    source?.close();
  };
}
