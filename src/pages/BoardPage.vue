<script setup lang="ts">
import { useHead } from "@unhead/vue";
import { computed, nextTick } from "vue";
import { site } from "~/shared/site";
import { useRouter } from "vue-router";
import AvailabilityBoard from "../components/AvailabilityBoard.vue";
import AlertForm from "../components/AlertForm.vue";
import VerdictHero from "../components/VerdictHero.vue";
import { useAvailability } from "../composables/useAvailability";
import { useNow } from "../composables/useNow";
import { providerById } from "../lib/providers";

const props = defineProps<{ provider: string }>();

// The route table names only providers the site knows; the default's copy backs a mistake.
const copy = computed(() => providerById(props.provider) ?? site.providers[0]);
const defaultCopy = computed(() => providerById(site.defaultProvider) ?? site.providers[0]);

// The pre-rendered page and index.html's shared description both come from here:
// useHead replaces the static meta by name, so the OVHcloud page never says "within seconds".
useHead(() => ({
  title: copy.value.title,
  meta: [{ name: "description", content: copy.value.description }],
}));

const { data, error, live, untracked } = useAvailability(props.provider);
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
  <div v-if="untracked" class="page-container not-tracked">
    <h1>This ServerSnag does not track {{ copy.label }}.</h1>
    <p class="muted"><RouterLink :to="defaultCopy.path">See the {{ defaultCopy.label }} board.</RouterLink></p>
  </div>
  <div v-else class="page-container">
    <VerdictHero :verdict="data?.verdict" :live="live" :stale="data?.stale" :copy="copy" />

    <section class="board-section" aria-labelledby="board-title">
      <h2 id="board-title" class="section-title">{{ copy.boardTitle }}</h2>
      <AvailabilityBoard v-if="data?.groups" :data="data" :now="now" :provider="provider" @watch="watch" />
      <p v-else-if="error" class="error">We can't reach ServerSnag right now. The board retries every 30 seconds.</p>
      <p v-else class="muted">Loading the board…</p>
    </section>

    <section id="get-alerts" class="get-alerts-section" aria-labelledby="get-alerts-title">
      <h2 id="get-alerts-title" class="section-title">Get an alert when it's back</h2>
      <AlertForm :data="data" :provider="provider" />
    </section>
  </div>
</template>

<style scoped>
.not-tracked { padding-block: var(--space-6) var(--space-8); }
.section-title { font-size: var(--text-xl); margin-bottom: var(--space-3); }
.get-alerts-section { padding-top: var(--space-8); scroll-margin-top: var(--space-4); }
</style>
