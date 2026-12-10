<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";
import { site } from "~/shared/site";
import ProviderBar from "~/src/components/ProviderBar.vue";
import { providerTabs } from "~/src/lib/providers";
import SiteHeader from "~/src/components/SiteHeader.vue";
import SiteLinks from "~/src/components/SiteLinks.vue";

const route = useRoute();
const tabs = computed(() => providerTabs(site.providers, route.meta.provider));
</script>

<template>
  <SiteHeader>
    <ProviderBar v-if="tabs.length" :tabs="tabs" />
  </SiteHeader>
  <main>
    <!-- Keyed by path: / to /ovh/ mounts a fresh page with its own board request and stream. -->
    <RouterView v-slot="{ Component, route: current }">
      <component :is="Component" :key="current.path" />
    </RouterView>
  </main>
  <footer class="footer page-container">
    <SiteLinks :links="site.footerNav" label="Footer" />
  </footer>
</template>

<style scoped>
.footer { padding-block: var(--space-8) var(--space-6); font-size: var(--text-sm); }
.footer :deep(li + li)::before { content: "·"; color: var(--color-muted); }
</style>
