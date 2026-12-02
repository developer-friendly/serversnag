// readFragmentToken reads t from "#t=…". Tokens travel in the fragment so they
// never reach a server log or a Referer header.
export function readFragmentToken(hash: string): string | null {
  return new URLSearchParams(hash.replace(/^#/, "")).get("t") || null;
}

// dropFragment removes the token from the address bar and the history entry.
export function dropFragment(): void {
  history.replaceState(history.state, "", location.pathname + location.search);
}
