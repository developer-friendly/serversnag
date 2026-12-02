import { beforeEach, describe, expect, it, vi } from "vitest";

const post = vi.fn();
vi.mock("../lib/api", () => ({
  api: { post: (...args: unknown[]) => post(...args) },
  apiError: async () => "This link is no longer valid.",
}));

const { useConfirm } = await import("./useConfirm");

describe("useConfirm", () => {
  beforeEach(() => post.mockReset());

  it("does not call the API before the click", () => {
    useConfirm("tok");
    expect(post).not.toHaveBeenCalled();
  });

  it("posts the token once on click and keeps the manage link", async () => {
    post.mockReturnValue({ json: async () => ({ manage_url: "https://serversnag.com/manage/#t=m" }) });
    const c = useConfirm("tok");
    await c.confirm();
    expect(post).toHaveBeenCalledWith("subscriptions/confirm", { json: { token: "tok" } });
    expect(c.state.value).toEqual({ kind: "done", manageUrl: "https://serversnag.com/manage/#t=m" });
  });

  it("shows the API's error", async () => {
    post.mockReturnValue({ json: async () => Promise.reject(new Error("410")) });
    const c = useConfirm("tok");
    await c.confirm();
    expect(c.state.value).toEqual({ kind: "error", message: "This link is no longer valid." });
  });
});
