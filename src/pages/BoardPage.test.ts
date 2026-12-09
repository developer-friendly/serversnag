// A provider the API does not track gets one sentence and a link, not a hero that keeps checking.
import { describe, expect, it, vi } from "vitest";
import { createSSRApp, defineComponent, h, ref } from "vue";
import { renderToString } from "vue/server-renderer";

vi.mock("@unhead/vue", () => ({ useHead: () => undefined }));
vi.mock("vue-router", () => ({ useRouter: () => ({}) }));
vi.mock("../composables/useNow", () => ({ useNow: () => ref(new Date()) }));
vi.mock("../composables/useAvailability", () => ({
  useAvailability: () => ({ data: ref(undefined), isLoading: ref(false), error: ref(new Error("404")), live: ref(false), untracked: ref(true) }),
}));

import BoardPage from "./BoardPage.vue";

describe("BoardPage for an untracked provider", () => {
  it("shows the sentence and the link, one h1, no hero, board or form", async () => {
    const app = createSSRApp({ render: () => h(BoardPage, { provider: "ovh" }) });
    app.component(
      "RouterLink",
      defineComponent({ props: { to: { type: String, required: true } }, setup: (p, { slots }) => () => h("a", { href: p.to }, slots.default?.()) }),
    );
    const html = await renderToString(app);
    expect(html).toContain("This ServerSnag does not track OVHcloud.");
    expect(html).toMatch(/<a href="\/"[^>]*>See the Hetzner Cloud board\.<\/a>/);
    expect(html.match(/<h1/g)).toHaveLength(1);
    for (const gone of ["Checking OVHcloud now.", "Reconnecting", "Get an alert", 'id="get-alerts"', "Every server, every datacenter"]) {
      expect(html).not.toContain(gone);
    }
  });
});
