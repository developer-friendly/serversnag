// One source for brand facts and repeated copy.

// Whatever names the operator or an address comes from the build's
// environment (VITE_*), and is empty without it: a build must not speak for
// someone else. The README lists the variables.
const env = import.meta.env;

/** The operator of this site, from VITE_LEGAL_*. Use the same name and address
 * in LEGAL_NAME / POSTAL_ADDRESS. Without a name, the privacy and terms pages
 * are left out. */
export const legal = {
  name: env.VITE_LEGAL_NAME ?? "",
  registryCode: env.VITE_LEGAL_REGISTRY_CODE ?? "",
  addressLine: env.VITE_LEGAL_ADDRESS ?? "",
  privacyEmail: env.VITE_PRIVACY_EMAIL ?? "",
};

/** A link in the header or footer: `to` is a route, `href` an external address. */
export type SiteLink = { label: string; to: string } | { label: string; href: string };

const sourceUrl = "https://github.com/developer-friendly/serversnag";
const docs: SiteLink = { label: "Docs", to: "/docs/mcp/" };
const source: SiteLink = { label: "Source", href: sourceUrl };
const sponsor: SiteLink = { label: "Sponsor", href: "https://github.com/sponsors/meysam81" };
/** The address assistants connect to, from VITE_MCP_URL. Empty leaves the docs page out. */
const mcpUrl = env.VITE_MCP_URL ?? "";
const legalPages = legal.name !== "";
const docsNav = mcpUrl ? [docs] : [];
const legalNav: SiteLink[] = legalPages ? [{ label: "Privacy", to: "/privacy/" }, { label: "Terms", to: "/terms/" }] : [];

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
  /** Where this site is served, from VITE_SITE_URL. Empty: the origin is not known at build time. */
  url: env.VITE_SITE_URL ?? "",
  sourceUrl,
  mcpUrl,
  /** Whether the privacy and terms pages exist: only with an operator to name. */
  legalPages,
  nav: [...docsNav, source] as readonly SiteLink[],
  footerNav: [...docsNav, ...legalNav, source, sponsor] as readonly SiteLink[],
  // Empty is the origin the page came from: the server that serves the site
  // also serves the API. `bun start` talks to a local API.
  apiBaseUrl: env.VITE_API_BASE_URL ?? (env.DEV ? "http://localhost:8080" : ""),
  legal,
  /** The provider of `/`, of a request with no `provider`, and of a watch without one. */
  defaultProvider: "hetzner",
  providers,
  // PostHog, from VITE_POSTHOG_KEY and VITE_POSTHOG_HOST. No key: no analytics.
  posthog: { apiKey: env.VITE_POSTHOG_KEY ?? "", apiHost: env.VITE_POSTHOG_HOST ?? "", uiHost: "https://eu.posthog.com" },
  tagline: "Alerts within seconds when Hetzner Cloud reports a sold-out server type orderable again.",
};
