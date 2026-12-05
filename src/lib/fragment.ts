import { type DraftResult, parseSetupFragment } from "./draft";

// readFragmentToken reads t from "#t=…". Tokens travel in the fragment so they
// never reach a server log or a Referer header.
export function readFragmentToken(hash: string): string | null {
  return new URLSearchParams(hash.replace(/^#/, "")).get("t") || null;
}

// dropFragment removes the token from the address bar and the history entry.
export function dropFragment(): void {
  history.replaceState(history.state, "", location.pathname + location.search);
}

// takeSetupDraft reads an agent's setup link and removes it from the address
// bar whether or not it was usable: the draft is held in memory from here on.
export function takeSetupDraft(): DraftResult {
  const result = parseSetupFragment(location.hash);
  if (result.kind !== "none") dropFragment();
  return result;
}
