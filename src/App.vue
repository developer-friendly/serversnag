<script setup lang="ts">
import { site } from "~/shared/site";
</script>

<template>
  <header class="topbar page-container">
    <RouterLink to="/" class="logo"><span class="logo__mark" aria-hidden="true"></span>{{ site.name }}</RouterLink>
  </header>
  <main>
    <RouterView />
  </main>
  <footer class="footer page-container">
    <p class="muted">
      <RouterLink to="/privacy/">Privacy</RouterLink>
      · <RouterLink to="/terms/">Terms</RouterLink>
      · <a :href="site.sourceUrl">Source</a>
    </p>
  </footer>
</template>

<style scoped>
.topbar { display: flex; align-items: center; padding-block: var(--space-4); }
.logo { display: inline-flex; align-items: center; gap: var(--space-2); font-weight: 700; font-size: var(--text-lg); color: var(--color-text); text-decoration: none; letter-spacing: -0.02em; }
.logo__mark { width: 0.7rem; height: 0.7rem; border-radius: 3px; background: var(--color-brand); }
.footer { padding-block: var(--space-8) var(--space-6); font-size: var(--text-sm); }
.footer a { color: var(--color-muted); }
</style>
