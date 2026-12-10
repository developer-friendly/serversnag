<script setup lang="ts">
import { site } from "~/shared/site";
import SiteHeader from "~/src/components/SiteHeader.vue";
import SiteLinks from "~/src/components/SiteLinks.vue";
</script>

<template>
  <SiteHeader />
  <main>
    <RouterView />
  </main>
  <footer class="footer page-container">
    <SiteLinks :links="site.footerNav" label="Footer" />
  </footer>
</template>

<style scoped>
.footer { padding-block: var(--space-8) var(--space-6); font-size: var(--text-sm); }
.footer :deep(li + li)::before { content: "·"; color: var(--color-muted); }
</style>
