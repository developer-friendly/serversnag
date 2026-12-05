import type { Router } from "vue-router";
import { type DraftResult, parseSetupFragment } from "./draft";

// readFragmentToken reads t from "#t=…". Tokens travel in the fragment so they
// never reach a server log or a Referer header.
export function readFragmentToken(hash: string): string | null {
  return new URLSearchParams(hash.replace(/^#/, "")).get("t") || null;
}

// dropFragment removes the fragment from the address bar and from session
// history. It goes through the router: a bare history.replaceState leaves the
// old URL in vue-router's own state, which its next push writes back into this
// history entry, so Back would bring the secret back.
export function dropFragment(router: Router): Promise<unknown> {
  const { path, query } = router.currentRoute.value;
  return router.replace({ path, query, hash: "" });
}

// takeSetupDraft reads an agent's setup link and removes it from the address
// bar whether or not it was usable: the draft is held in memory from here on.
export function takeSetupDraft(router: Router): DraftResult {
  const result = parseSetupFragment(location.hash);
  if (result.kind !== "none") void dropFragment(router);
  return result;
}
