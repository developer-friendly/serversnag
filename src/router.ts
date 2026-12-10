import type { RouteRecordRaw } from "vue-router";

declare module "vue-router" {
  interface RouteMeta {
    /** The provider whose tab the provider bar marks current; absent on pages that have no bar. */
    provider?: string;
  }
}

export const routes: RouteRecordRaw[] = [
  { path: "/", name: "home", component: () => import("./pages/BoardPage.vue"), props: { provider: "hetzner" }, meta: { provider: "hetzner" } },
  { path: "/ovh/", name: "ovh", component: () => import("./pages/BoardPage.vue"), props: { provider: "ovh" }, meta: { provider: "ovh" } },
  { path: "/types/:type/", name: "type", meta: { provider: "hetzner" }, component: () => import("./pages/TypePage.vue") },
  { path: "/manage/", name: "manage", component: () => import("./pages/ManagePage.vue") },
  { path: "/confirm/", name: "confirm", component: () => import("./pages/ConfirmPage.vue") },
  { path: "/unsubscribe/", name: "unsubscribe", component: () => import("./pages/UnsubscribePage.vue") },
  { path: "/privacy/", name: "privacy", component: () => import("./pages/PrivacyPage.vue") },
  { path: "/terms/", name: "terms", component: () => import("./pages/TermsPage.vue") },
  { path: "/docs/mcp/", name: "docs-mcp", component: () => import("./pages/McpDocsPage.vue") },
  { path: "/:pathMatch(.*)*", name: "not-found", component: () => import("./pages/NotFoundPage.vue") },
];
