import type { RouteRecordRaw } from "vue-router";

export const routes: RouteRecordRaw[] = [
  { path: "/", name: "home", component: () => import("./pages/HomePage.vue") },
  { path: "/types/:type/", name: "type", component: () => import("./pages/TypePage.vue") },
  { path: "/manage/", name: "manage", component: () => import("./pages/ManagePage.vue") },
  { path: "/confirm/", name: "confirm", component: () => import("./pages/ConfirmPage.vue") },
  { path: "/unsubscribe/", name: "unsubscribe", component: () => import("./pages/UnsubscribePage.vue") },
  { path: "/privacy/", name: "privacy", component: () => import("./pages/PrivacyPage.vue") },
  { path: "/terms/", name: "terms", component: () => import("./pages/TermsPage.vue") },
  { path: "/docs/mcp/", name: "docs-mcp", component: () => import("./pages/McpDocsPage.vue") },
  { path: "/:pathMatch(.*)*", name: "not-found", component: () => import("./pages/NotFoundPage.vue") },
];
