import { QueryClient, VueQueryPlugin } from "@tanstack/vue-query";
import { ViteSSG } from "vite-ssg";
import "~/shared/design-tokens.css";
import "./styles/base.css";
import App from "./App.vue";
import { initAnalytics } from "./lib/analytics";
import { registerTools } from "./lib/webmcp";
import { routes } from "./router";

export const createApp = ViteSSG(App, { routes, base: import.meta.env.BASE_URL }, ({ app, isClient }) => {
  if (isClient) {
    void initAnalytics();
    void registerTools();
  }
  const queryClient = new QueryClient({
    defaultOptions: { queries: { staleTime: 30_000, refetchOnWindowFocus: true, retry: 1 } },
  });
  app.use(VueQueryPlugin, { queryClient });
});
