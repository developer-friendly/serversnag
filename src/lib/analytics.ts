// Product analytics: PostHog, cookieless, explicit events only. Nothing loads
// or captures outside the production site, so builds for PRs and the e2e never
// report.
import type { PostHog } from "posthog-js";
import { site } from "~/shared/site";

export type AnalyticsEvent =
  | "setup_link_opened"
  | "alert_setup_completed"
  | "alert_setup_failed"
  | "alert_email_confirmed"
  | "test_alert_sent"
  | "alerts_paused"
  | "alerts_resumed"
  | "alerts_stopped"
  | "alerts_unsubscribed"
  | "console_link_clicked"
  | "hcloud_command_copied";

type Props = Record<string, string | number | boolean>;

/** scrubUrl drops the query and the fragment: tokens ride in #t= and ?t=. */
export function scrubUrl(url: string): string {
  const cut = url.search(/[?#]/);
  return cut === -1 ? url : url.slice(0, cut);
}

function scrubValues(props: Record<string, unknown> | undefined): Record<string, unknown> | undefined {
  if (!props) return props;
  return Object.fromEntries(Object.entries(props).map(([k, v]) => [k, typeof v === "string" && /^https?:\/\//.test(v) ? scrubUrl(v) : v]));
}

interface ScrubbableEvent {
  properties?: Record<string, unknown>;
  $set?: Record<string, unknown>;
  $set_once?: Record<string, unknown>;
}

/** scrubEvent is PostHog's before_send: every URL-valued property loses its query and fragment. */
export function scrubEvent<T extends ScrubbableEvent>(event: T | null): T | null {
  if (!event) return event;
  return { ...event, properties: scrubValues(event.properties), $set: scrubValues(event.$set), $set_once: scrubValues(event.$set_once) };
}

/** Analytics run only with a project key, and only on the site the build was made for. */
export const analyticsEnabled = (hostname: string, apiKey: string = site.posthog.apiKey, siteUrl: string = site.url) =>
  apiKey !== "" && siteUrl !== "" && hostname === new URL(siteUrl).hostname;

let client: PostHog | undefined;

export async function initAnalytics(): Promise<void> {
  if (import.meta.env.SSR || !analyticsEnabled(location.hostname)) return;
  // The no-external build never fetches scripts at run time (strict CSP).
  const { default: posthog } = await import("posthog-js/no-external");
  posthog.init(site.posthog.apiKey, {
    api_host: site.posthog.apiHost,
    ui_host: site.posthog.uiHost,
    defaults: "2026-01-30",
    cookieless_mode: "always",
    person_profiles: "identified_only",
    autocapture: false,
    disable_session_recording: true,
    disable_surveys: true,
    capture_exceptions: true,
    before_send: (event) => scrubEvent(event),
  });
  client = posthog;
}

export function track(event: AnalyticsEvent, props?: Props): void {
  client?.capture(event, props);
}
