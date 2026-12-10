// The board stops streaming, polling and retrying only on the API's word that it
// does not track the provider, never on any 404, and streams again once it does.
import { afterEach, describe, expect, it, vi } from "vitest";
import { effectScope, nextTick, type Ref } from "vue";
import { api } from "../lib/api";

const hooks = vi.hoisted(() => ({ mounted: [] as (() => void)[], unmounted: [] as (() => void)[] }));
vi.mock("vue", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue")>()),
  onMounted: (fn: () => void) => void hooks.mounted.push(fn),
  onBeforeUnmount: (fn: () => void) => void hooks.unmounted.push(fn),
}));

interface Options {
  refetchInterval: (q: { state: { error: unknown } }) => number | false;
  retry: (count: number, err: unknown) => boolean;
}
const query = vi.hoisted(() => ({ options: undefined as unknown as Options, error: undefined as unknown as Ref<unknown> }));
vi.mock("@tanstack/vue-query", async () => {
  const { ref } = await import("vue");
  return {
    useQueryClient: () => ({ setQueryData: () => undefined, invalidateQueries: async () => undefined }),
    useQuery: (options: Options) => {
      query.options = options;
      query.error = ref(null);
      return { data: ref(undefined), error: query.error };
    },
  };
});

const stream = vi.hoisted(() => ({ open: vi.fn(), close: vi.fn() }));
vi.mock("../lib/liveStream", () => ({
  openLiveStream: (url: string) => {
    stream.open(url);
    return stream.close;
  },
}));

const { useAvailability } = await import("./useAvailability");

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
const notTracked = () => failWith(404, { error: "That provider is not tracked here.", code: "unknown_provider" });

let scope = effectScope();
function mount(provider: string) {
  hooks.mounted.length = 0;
  hooks.unmounted.length = 0;
  stream.open.mockClear();
  stream.close.mockClear();
  scope = effectScope();
  const board = scope.run(() => useAvailability(provider))!;
  scope.run(() => hooks.mounted.forEach((fn) => fn()));
  return board;
}
afterEach(() => {
  hooks.unmounted.forEach((fn) => fn());
  scope.stop();
});

describe("useAvailability", () => {
  it("closes the stream and stops polling and retrying when the API does not track the provider", async () => {
    const board = mount("ovh");
    expect(stream.open).toHaveBeenCalledTimes(1);
    query.error.value = await notTracked();
    await nextTick();
    expect(board.untracked.value).toBe(true);
    expect(stream.close).toHaveBeenCalledTimes(1);
    expect(query.options.refetchInterval({ state: { error: query.error.value } })).toBe(false);
    expect(query.options.retry(0, query.error.value)).toBe(false);
  });

  it("keeps streaming, polling and retrying after a bare 404", async () => {
    const board = mount("hetzner");
    query.error.value = await failWith(404);
    await nextTick();
    expect(board.untracked.value).toBe(false);
    expect(stream.close).not.toHaveBeenCalled();
    expect(query.options.refetchInterval({ state: { error: query.error.value } })).toBe(30_000);
    expect(query.options.retry(0, query.error.value)).toBe(true);
  });

  it("retries an ordinary error once, as the query client's default does, and a not-tracked answer never", async () => {
    mount("hetzner");
    for (const err of [await failWith(500, { error: "boom" }), await failWith(404), new TypeError("Failed to fetch")]) {
      expect(query.options.retry(0, err)).toBe(true);
      expect(query.options.retry(1, err)).toBe(false);
    }
    expect(query.options.retry(0, await notTracked())).toBe(false);
  });

  it("opens the stream again once the provider is tracked again", async () => {
    const board = mount("ovh");
    query.error.value = await notTracked();
    await nextTick();
    query.error.value = null;
    await nextTick();
    expect(board.untracked.value).toBe(false);
    expect(stream.open).toHaveBeenCalledTimes(2);
    expect(stream.open.mock.calls[1]).toEqual(stream.open.mock.calls[0]);
  });
});
