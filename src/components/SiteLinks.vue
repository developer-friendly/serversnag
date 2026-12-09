<script setup lang="ts">
import type { SiteLink } from "~/shared/site";

defineProps<{ links: readonly SiteLink[]; label: string }>();
</script>

<template>
  <nav :aria-label="label" class="site-links">
    <ul>
      <li v-for="link in links" :key="link.label">
        <RouterLink v-if="'to' in link" :to="link.to">{{ link.label }}</RouterLink>
        <a v-else :href="link.href">{{ link.label }}</a>
      </li>
    </ul>
  </nav>
</template>

<style scoped>
ul { display: flex; flex-wrap: wrap; align-items: center; margin: 0; padding: 0; list-style: none; }
a { display: inline-flex; align-items: center; min-height: 44px; padding-inline: var(--space-2); font-size: var(--text-sm); font-weight: 500; color: var(--color-muted); text-decoration: none; }
a:hover { color: var(--color-text); }
a[aria-current="page"] { color: var(--color-text); text-decoration: underline; text-decoration-color: var(--color-brand); text-decoration-thickness: 2px; text-underline-offset: 0.35em; }
</style>
