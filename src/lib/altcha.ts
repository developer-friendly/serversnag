// The slice of the ALTCHA widget the alert form uses.
export interface AltchaLike extends EventTarget {
  getState(): string;
  verify(): Promise<{ payload: string } | null>;
}

// trackAltcha follows a widget's events and returns proof(): the payload it
// already solved, the one a running solve is about to produce, or a fresh one.
// A second verify() while auto="onload" is still solving never settles.
export function trackAltcha(w: AltchaLike): () => Promise<string> {
  let payload = "";
  w.addEventListener("statechange", (e) => {
    const d = (e as CustomEvent<{ state: string; payload?: string }>).detail;
    payload = d.state === "verified" ? (d.payload ?? "") : "";
  });
  return async () => {
    if (payload) return payload;
    if (w.getState() === "verifying") {
      return new Promise((resolve) =>
        w.addEventListener("verified", (e) => resolve((e as CustomEvent<{ payload?: string }>).detail.payload ?? ""), { once: true }),
      );
    }
    return (await w.verify())?.payload ?? "";
  };
}
