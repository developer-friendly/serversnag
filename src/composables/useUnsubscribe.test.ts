import { beforeEach, describe, expect, it, vi } from "vitest";

const post = vi.fn();
vi.mock("../lib/api", () => ({
  api: { post: (...args: unknown[]) => post(...args) },
  apiError: async () => "This link is no longer valid.",
}));

const { useUnsubscribe } = await import("./useUnsubscribe");

describe("useUnsubscribe", () => {
  beforeEach(() => post.mockReset());

  it("does not call the API before the click", () => {
    useUnsubscribe("tok");
    expect(post).not.toHaveBeenCalled();
  });

  it("posts the token once on click", async () => {
    post.mockReturnValue({ json: async () => ({ ok: true }) });
    const u = useUnsubscribe("tok");
    await u.unsubscribe();
    await u.unsubscribe();
    expect(post).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith("unsubscribe", { searchParams: { t: "tok" } });
    expect(u.state.value).toEqual({ kind: "done" });
  });

  it("shows the API's error", async () => {
    post.mockReturnValue({ json: async () => Promise.reject(new Error("401")) });
    const u = useUnsubscribe("tok");
    await u.unsubscribe();
    expect(u.state.value).toEqual({ kind: "error", message: "This link is no longer valid." });
  });
});
