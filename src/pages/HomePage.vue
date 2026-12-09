<script setup lang="ts">
import { useHead } from "@unhead/vue";
import { nextTick } from "vue";
import { site } from "~/shared/site";
import { useRouter } from "vue-router";
import AvailabilityBoard from "../components/AvailabilityBoard.vue";
import AlertForm from "../components/AlertForm.vue";
import VerdictHero from "../components/VerdictHero.vue";
import { useAvailability } from "../composables/useAvailability";
import { useNow } from "../composables/useNow";

useHead({
  title: "Hetzner Cloud availability alerts in seconds | ServerSnag",
  meta: [
    {
      name: "description",
      content:
        "Live Hetzner Cloud availability for every server type and location. Get an alert within seconds when a sold-out type is orderable again. Free, no account.",
    },
  ],
});

const { data, error, live } = useAvailability(site.defaultProvider);
const now = useNow();
const router = useRouter();

// A sold-out cell pre-fills the alert form through the URL, so the choice survives a reload.
async function watch(type: string, location: string) {
  await router.replace({ query: { type, location }, hash: "#get-alerts" });
  await nextTick();
  document.getElementById("get-alerts")?.scrollIntoView({ block: "start" });
}
</script>

<template>
  <div class="page-container">
    <VerdictHero :verdict="data?.verdict" :live="live" :stale="data?.stale" />

    <section class="board-section" aria-labelledby="board-title">
      <h2 id="board-title" class="section-title">Every server type, every location</h2>
      <AvailabilityBoard v-if="data?.groups" :data="data" :now="now" :provider="site.defaultProvider" @watch="watch" />
      <p v-else-if="error" class="error">We can't reach ServerSnag right now. The board retries every 30 seconds.</p>
      <p v-else class="muted">Loading the board…</p>
    </section>

    <section id="get-alerts" class="get-alerts-section" aria-labelledby="get-alerts-title">
      <h2 id="get-alerts-title" class="section-title">Get an alert when it's back</h2>
      <AlertForm :data="data" />
    </section>
  </div>
</template>

<style scoped>
.section-title { font-size: var(--text-xl); margin-bottom: var(--space-3); }
.get-alerts-section { padding-top: var(--space-8); scroll-margin-top: var(--space-4); }
</style>
