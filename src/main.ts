import { QueryClient, VueQueryPlugin } from "@tanstack/vue-query";
import { InferSeoMetaPlugin } from "@unhead/vue/plugins";
import { ViteSSG } from "vite-ssg";
import { site } from "~/shared/site";
import "~/shared/design-tokens.css";
import "./styles/base.css";
import App from "./App.vue";
import { initAnalytics } from "./lib/analytics";
import { registerTools } from "./lib/webmcp";
import { routes } from "./router";

export const createApp = ViteSSG(App, { routes, base: import.meta.env.BASE_URL }, ({ app, head, isClient }) => {
  // Share cards: og:title and og:description follow each page's own title and
  // description. The image needs an absolute address, so only a build that
  // knows its origin names one (scripts/check-prerender.ts holds this).
  head?.use(InferSeoMetaPlugin());
  if (site.url) {
    head?.push({
      meta: [
        { property: "og:site_name", content: site.name },
        { property: "og:type", content: "website" },
        { property: "og:image", content: `${site.url.replace(/\/$/, "")}/og.png` },
        { property: "og:image:width", content: "1200" },
        { property: "og:image:height", content: "630" },
      ],
    });
  }
  if (isClient) {
    void initAnalytics();
    void registerTools();
  }
  const queryClient = new QueryClient({
    defaultOptions: { queries: { staleTime: 30_000, refetchOnWindowFocus: true, retry: 1 } },
  });
  app.use(VueQueryPlugin, { queryClient });
});
