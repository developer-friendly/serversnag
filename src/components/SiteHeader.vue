<script setup lang="ts">
import { site } from "~/shared/site";
import SiteLinks from "./SiteLinks.vue";
</script>

<template>
  <header class="header">
    <div class="header__row page-container">
      <RouterLink to="/" class="logo"><span class="logo__mark" aria-hidden="true"></span>{{ site.name }}</RouterLink>
      <SiteLinks :links="site.nav" label="Site" />
    </div>
    <slot />
  </header>
</template>

<style scoped>
.header { border-bottom: 1px solid var(--color-border); }
.header__row { display: flex; align-items: center; justify-content: space-between; gap: var(--space-2); padding-block: var(--space-2); }
.logo { display: inline-flex; align-items: center; gap: var(--space-2); font-weight: 700; font-size: var(--text-lg); color: var(--color-text); text-decoration: none; letter-spacing: -0.02em; }
.logo__mark { width: 0.7rem; height: 0.7rem; border-radius: 3px; background: var(--color-brand); }
</style>
