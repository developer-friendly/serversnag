<script setup lang="ts">
import type { ProviderSite } from "~/shared/site";
import type { VerdictBody } from "../lib/types";

// stale: the API says the provider has stopped answering, so the board is not live
// even while the stream is connected.
defineProps<{ verdict?: VerdictBody; live: boolean; stale?: boolean; copy: ProviderSite }>();
</script>

<template>
  <section class="hero">
    <h1 class="eyebrow">
      <span class="led" :class="{ 'led--on': live && !stale }" aria-hidden="true"></span>
      {{ copy.eyebrow }}
    </h1>
    <div role="status" aria-live="polite">
      <p class="headline">{{ verdict?.headline ?? copy.checking.headline }}</p>
      <p class="detail muted">
        {{ verdict?.detail ?? copy.checking.detail }}
        <span v-if="!live"> Reconnecting to live updates.</span>
      </p>
    </div>
    <a href="#get-alerts" class="btn btn--primary">Get an alert</a>
  </section>
</template>

<style scoped>
.hero { padding-block: var(--space-8) var(--space-6); display: grid; gap: var(--space-3); justify-items: start; }
.eyebrow { display: inline-flex; align-items: center; gap: var(--space-2); font-size: var(--text-sm); font-weight: 500; color: var(--color-muted); letter-spacing: 0; }
.led { width: 0.55rem; height: 0.55rem; border-radius: var(--radius-pill); background: var(--color-border-strong); }
.led--on { background: var(--color-brand); box-shadow: 0 0 0 3px var(--color-brand-soft); animation: blink 2.4s ease-in-out infinite; }
.headline { margin: 0; font-size: var(--text-2xl); font-weight: 600; line-height: 1.15; letter-spacing: -0.02em; text-wrap: balance; }
.detail { margin: 0 0 var(--space-3); font-size: var(--text-lg); }
@keyframes blink { 50% { opacity: 0.45; } }
</style>
