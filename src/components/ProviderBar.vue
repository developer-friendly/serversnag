<script setup lang="ts">
import type { providerTabs } from "../lib/providers";

defineProps<{ tabs: ReturnType<typeof providerTabs> }>();
</script>

<template>
  <nav aria-label="Providers" class="provider-bar">
    <ul class="page-container">
      <li v-for="tab in tabs" :key="tab.id">
        <!-- Set by hand: a type page is not an exact match for "/", so the router's own mark would miss it. -->
        <RouterLink :to="tab.path" :aria-current="tab.current ? 'page' : undefined">{{ tab.label }}</RouterLink>
      </li>
    </ul>
  </nav>
</template>

<style scoped>
.provider-bar { overflow-x: auto; }
ul { display: flex; flex-wrap: nowrap; gap: var(--space-2); margin-block: 0; padding-block: 0; list-style: none; white-space: nowrap; }
li { flex: none; }
/* The ring is drawn inside the 44px target: the row's sideways scroll would clip it outside. */
a { display: inline-flex; align-items: center; min-height: 44px; padding-inline: var(--space-2); border-bottom: 2px solid transparent; font-size: var(--text-sm); font-weight: 500; color: var(--color-muted); text-decoration: none; outline-offset: -2px; }
a:hover { color: var(--color-text); }
a[aria-current="page"] { color: var(--color-text); border-bottom-color: var(--tab-on-border); }
</style>
