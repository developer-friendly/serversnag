// One source for brand facts and repeated copy.

/** The operator of serversnag.com. Self-hosting? Put your own entity here,
 * and the same name and address in LEGAL_NAME / POSTAL_ADDRESS. */
export const legal = {
  name: "Developer Friendly OÜ",
  registryCode: "16511866",
  addressLine: "Jõe tn 3-305, Kesklinna linnaosa, 10151 Tallinn, Harju maakond, Estonia",
  privacyEmail: "privacy@serversnag.com",
} as const;

export const site = {
  name: "ServerSnag",
  url: "https://serversnag.com",
  sourceUrl: "https://github.com/developer-friendly/serversnag",
  // Production by default, so CI's build is the one that ships; `bun start`
  // and the e2e point elsewhere.
  apiBaseUrl: import.meta.env.VITE_API_BASE_URL ?? (import.meta.env.DEV ? "http://localhost:8080" : "https://api.serversnag.com"),
  legal,
  // PostHog EU project for ServerSnag. The key is public (it ships in every
  // page); empty keeps analytics off.
  posthog: { apiKey: "phc_tnJuEQE3rNLynFKi8woSACGoLh37c5UyvtkjRkanLoYu", apiHost: "https://u.serversnag.com", uiHost: "https://eu.posthog.com" }, // gitleaks:allow
  tagline: "Alerts within seconds when Hetzner Cloud reports a sold-out server type orderable again.",
} as const;
