import { site, type ProviderSite } from "~/shared/site";
import type { Watch } from "./types";

export const providerById = (id: string): ProviderSite | undefined => site.providers.find((p) => p.id === id);

/** The provider a watch belongs to: one saved before providers existed is Hetzner's. */
export const providerOf = (w: Watch): string => w.provider ?? site.defaultProvider;

/** The providers whose boards the manage page loads: those of the watches, then the picked one; each once. */
export const providersOf = (watches: Watch[], picked: string): string[] => [...new Set([...watches.map(providerOf), picked])];

/** The query a request adds for a provider; the default provider's requests carry none. */
export const providerQuery = (id: string): { provider: string } | undefined =>
  id === site.defaultProvider ? undefined : { provider: id };

export interface ProviderTab {
  id: string;
  label: string;
  path: string;
  current: boolean;
}

/** The provider bar's tabs; none when there is nothing to switch between. */
export function providerTabs(providers: readonly ProviderSite[], currentId: string | undefined): ProviderTab[] {
  if (providers.length < 2 || !currentId) return [];
  return providers.map((p) => ({ id: p.id, label: p.label, path: p.path, current: p.id === currentId }));
}

/** How often the board polls: never for a provider the API does not track, slowly
 * while the live stream is up (the verdict carries the check age), faster while it is down. */
export const pollInterval = (live: boolean, untracked: boolean): number | false => (untracked ? false : live ? 60_000 : 30_000);
