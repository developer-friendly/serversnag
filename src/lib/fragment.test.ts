import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory, createRouter, type Router } from "vue-router";
import { dropFragment, readFragmentToken, takeSetupDraft } from "./fragment";

describe("readFragmentToken", () => {
  it.each([
    ["#t=abc", "abc"],
    ["#t=a.b_c-d", "a.b_c-d"],
    ["#x=1", null],
    ["#t=", null],
    ["", null],
  ])("%s → %s", (hash, want) => {
    expect(readFragmentToken(hash)).toBe(want);
  });
});

async function routerAt(url: string): Promise<Router> {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/:rest(.*)*", component: { render: () => null } }] });
  await router.push(url);
  return router;
}

describe("dropFragment", () => {
  it.each([
    ["/manage/#t=secret", "/manage/"],
    ["/?type=cax21&location=fsn1#setup=abc", "/?type=cax21&location=fsn1"],
  ])("%s → %s, through the router so its own state forgets the fragment", async (from, want) => {
    const router = await routerAt(from);
    await dropFragment(router);
    expect(router.currentRoute.value.fullPath).toBe(want);
    expect(router.currentRoute.value.hash).toBe("");
  });
});

describe("takeSetupDraft", () => {
  let router: Router;
  let replace: ReturnType<typeof vi.spyOn>;
  const at = async (hash: string) => {
    vi.stubGlobal("location", { hash });
    router = await routerAt("/" + hash);
    replace = vi.spyOn(router, "replace");
  };
  beforeEach(() => vi.restoreAllMocks());
  afterEach(() => vi.unstubAllGlobals());

  const b64 = (o: unknown) => btoa(JSON.stringify(o)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const draft = { v: 1, channel: "email", target: "you@example.com", watches: [{ server_type: "cax21", location: "fsn1", provider: "hetzner" }] };

  it("reads a valid draft and clears the fragment", async () => {
    await at("#setup=" + b64(draft));
    expect(takeSetupDraft(router).kind).toBe("ok");
    await replace.mock.results[0]?.value;
    expect(router.currentRoute.value.fullPath).toBe("/");
  });

  it("ignores garbage and still clears the fragment", async () => {
    await at("#setup=%%%");
    expect(takeSetupDraft(router)).toEqual({ kind: "ignored", reason: "malformed" });
    await replace.mock.results[0]?.value;
    expect(router.currentRoute.value.hash).toBe("");
  });

  it("leaves other fragments alone", async () => {
    await at("#get-alerts");
    expect(takeSetupDraft(router)).toEqual({ kind: "none" });
    expect(replace).not.toHaveBeenCalled();
    expect(router.currentRoute.value.hash).toBe("#get-alerts");
  });
});
