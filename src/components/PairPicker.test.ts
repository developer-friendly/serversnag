// The manage page's picker, on a provider the API does not track, says so in the board page's words.
import { describe, expect, it } from "vitest";
import { createSSRApp, h } from "vue";
import { renderToString } from "vue/server-renderer";
import { site } from "~/shared/site";
import PairPicker from "./PairPicker.vue";

const picker = (untracked: boolean) =>
  renderToString(createSSRApp({ render: () => h(PairPicker, { modelValue: [], provider: "ovh", boards: {}, providers: site.providers, untracked }) }));

describe("PairPicker", () => {
  it("says under its disabled selects that the API does not track the provider", async () => {
    const html = await picker(true);
    expect(html).toMatch(/<p class="muted hint"[^>]*>This ServerSnag does not track OVHcloud\.<\/p>/);
    expect(html.match(/<select[^>]*disabled/g)).toHaveLength(2);
    expect(html.indexOf("does not track")).toBeGreaterThan(html.lastIndexOf("</select>"));
  });

  it("says nothing of the kind while the board loads", async () => {
    expect(await picker(false)).not.toContain("does not track");
  });
});
