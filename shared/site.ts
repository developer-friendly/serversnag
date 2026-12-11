// One source for brand facts and repeated copy.

/** The operator of serversnag.com. Self-hosting? Put your own entity here,
 * and the same name and address in LEGAL_NAME / POSTAL_ADDRESS. */
export const legal = {
  name: "Developer Friendly OÜ",
  registryCode: "16511866",
  addressLine: "Jõe tn 3-305, Kesklinna linnaosa, 10151 Tallinn, Harju maakond, Estonia",
  privacyEmail: "privacy@serversnag.com",
} as const;

/** A link in the header or footer: `to` is a route, `href` an external address. */
export type SiteLink = { label: string; to: string } | { label: string; href: string };

const sourceUrl = "https://github.com/developer-friendly/serversnag";
const docs: SiteLink = { label: "Docs", to: "/docs/mcp/" };
const source: SiteLink = { label: "Source", href: sourceUrl };
const sponsor: SiteLink = { label: "Sponsor", href: "https://github.com/sponsors/meysam81" };

/** What differs between providers on the site: routing and copy only. The API
 * sends everything about a board (names, prices, notes, order labels). */
export interface ProviderSite {
  id: string;
  label: string;
  path: string;
  eyebrow: string;
  /** Shown before the first answer. */
  checking: { headline: string; detail: string };
  title: string;
  description: string;
  boardTitle: string;
  /** What a row is called, and the word for a place. */
  thing: string;
  place: string;
  /** The order panel's two provider phrases and the order button's aria verb. */
  order: { soon: string; where: string; aria: string };
  /** Whether a row links to a page of its own. */
  rowPages: boolean;
}

const providers: readonly ProviderSite[] = [
  {
    id: "hetzner",
    label: "Hetzner Cloud",
    path: "/",
    eyebrow: "Hetzner Cloud availability, live",
    checking: { headline: "Checking Hetzner now.", detail: "Every server type in every location, checked every few seconds." },
    title: "Hetzner Cloud availability alerts in seconds | ServerSnag",
    description:
      "Live Hetzner Cloud availability for every server type and location. Get an alert within seconds when a sold-out type is orderable again. Free, no account.",
    boardTitle: "Every server type, every location",
    thing: "Server type",
    place: "location",
    order: { soon: "Create it soon", where: "The console", aria: "create it" },
    rowPages: true,
  },
  {
    id: "ovh",
    label: "OVHcloud",
    path: "/ovh/",
    eyebrow: "OVHcloud dedicated server availability, live",
    checking: {
      headline: "Checking OVHcloud now.",
      detail: "Every Kimsufi, So you Start and Rise server in every datacenter, checked every minute.",
    },
    title: "OVHcloud Kimsufi, So you Start and Rise availability alerts | ServerSnag",
    description:
      "Live OVHcloud Kimsufi, So you Start and Rise availability for every server and datacenter. Get an alert when a sold-out server is orderable again. Free, no account.",
    boardTitle: "Every server, every datacenter",
    thing: "Server",
    place: "datacenter",
    order: { soon: "Order it soon", where: "OVHcloud's site", aria: "order it" },
    rowPages: false,
  },
];

export const site = {
  name: "ServerSnag",
  url: "https://serversnag.com",
  sourceUrl,
  mcpUrl: "https://mcp.serversnag.com/mcp",
  nav: [docs, source] as readonly SiteLink[],
  footerNav: [docs, { label: "Privacy", to: "/privacy/" }, { label: "Terms", to: "/terms/" }, source, sponsor] as readonly SiteLink[],
  // Production by default, so CI's build is the one that ships; `bun start`
  // and the e2e point elsewhere.
  apiBaseUrl: import.meta.env.VITE_API_BASE_URL ?? (import.meta.env.DEV ? "http://localhost:8080" : "https://api.serversnag.com"),
  legal,
  /** The provider of `/`, of a request with no `provider`, and of a watch without one. */
  defaultProvider: "hetzner",
  providers,
  // PostHog EU project for ServerSnag. The key is public (it ships in every
  // page); empty keeps analytics off.
  posthog: { apiKey: "phc_tnJuEQE3rNLynFKi8woSACGoLh37c5UyvtkjRkanLoYu", apiHost: "https://u.serversnag.com", uiHost: "https://eu.posthog.com" }, // gitleaks:allow
  tagline: "Alerts within seconds when Hetzner Cloud reports a sold-out server type orderable again.",
} as const;
