<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query";
import { useHead } from "@unhead/vue";
import { computed, nextTick } from "vue";
import { site } from "~/shared/site";
import { useRoute, useRouter } from "vue-router";
import serverTypes from "~/shared/server-types.json";
import AvailabilityBoard from "../components/AvailabilityBoard.vue";
import AlertForm from "../components/AlertForm.vue";
import { useAvailability } from "../composables/useAvailability";
import { useNow } from "../composables/useNow";
import { api } from "../lib/api";
import { specsLine } from "../lib/availability";
import type { AvailabilityResponse, ServerTypeResponse } from "../lib/types";

const route = useRoute();
const router = useRouter();
const name = computed(() => String(route.params.type ?? "").toLowerCase());
// The committed snapshot renders specs at build time; live status hydrates.
const info = computed(() => serverTypes.find((t) => t.name === name.value));
const upper = computed(() => name.value.toUpperCase());

useHead(() => ({
  title: `Hetzner ${upper.value} availability: alerts in seconds | ServerSnag`,
  meta: [
    {
      name: "description",
      content: `Get an alert within seconds when Hetzner reports ${upper.value} orderable in your location. Free, no account.`,
    },
  ],
}));

const { data, live } = useAvailability(site.defaultProvider);
const now = useNow();
const stats = useQuery({
  queryKey: ["server-type", name],
  queryFn: () => api.get(`server-types/${name.value}`).json<ServerTypeResponse>(),
  enabled: () => !import.meta.env.SSR && !!info.value,
  staleTime: 60_000,
});

// The board, narrowed to this type and the locations that sell it.
const row = computed<AvailabilityResponse | undefined>(() => {
  const d = data.value;
  if (!d) return undefined;
  const sold = new Set(d.cells.filter((c) => c.server_type === name.value).map((c) => c.location));
  return { ...d, server_types: d.server_types.filter((t) => t.name === name.value), locations: d.locations.filter((l) => sold.has(l.name)) };
});

const city = (code: string) => data.value?.locations.find((l) => l.name === code)?.city ?? code;

async function watchPair(type: string, location: string) {
  await router.replace({ query: { type, location }, hash: "#get-alerts" });
  await nextTick();
  document.getElementById("get-alerts")?.scrollIntoView({ block: "start" });
}
</script>

<template>
  <div class="page-container page">
    <template v-if="info">
      <header class="head">
        <p class="eyebrow"><RouterLink to="/">All server types</RouterLink> / {{ upper }}</p>
        <h1>Hetzner {{ upper }} availability</h1>
        <p class="specs">{{ specsLine(info) }}</p>
        <p class="muted">
          Alerts within seconds when Hetzner reports {{ upper }} orderable again.
          <span v-if="!live">Reconnecting to live updates.</span>
        </p>
        <a href="#get-alerts" class="btn btn--primary">Get an alert for {{ upper }}</a>
      </header>

      <section aria-labelledby="now-title">
        <h2 id="now-title" class="section-title">Right now</h2>
        <!-- Always present, so screen readers announce the note when it appears. -->
        <p class="muted stale-note" role="status"><template v-if="row?.stale">{{ row.verdict.headline }} {{ row.verdict.detail }}</template></p>
        <AvailabilityBoard v-if="row?.server_types.length" :data="row" :now="now" @watch="watchPair" />
        <p v-else-if="data" class="muted">Hetzner doesn't list {{ upper }} right now.</p>
        <p v-else class="muted">Loading live status…</p>
      </section>

      <section aria-labelledby="history-title">
        <h2 id="history-title" class="section-title">Last 30 days</h2>
        <p class="muted hint">How often {{ upper }} came back, and how long it stayed orderable.</p>
        <table v-if="stats.data.value?.stats.length" class="stats">
          <thead>
            <tr><th scope="col">Location</th><th scope="col">Came back</th><th scope="col">Typically orderable for</th></tr>
          </thead>
          <tbody>
            <tr v-for="s in stats.data.value.stats" :key="s.location">
              <th scope="row">{{ city(s.location) }} <span class="code">{{ s.location }}</span></th>
              <td>{{ s.times_orderable }} {{ s.times_orderable === 1 ? "time" : "times" }}</td>
              <td>{{ s.median_window_minutes < 1 ? "under a minute" : `${Math.round(s.median_window_minutes)} min` }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else-if="stats.data.value" class="muted">No comebacks recorded yet.</p>
      </section>

      <section id="get-alerts" class="get-alerts-section" aria-labelledby="get-alerts-title">
        <h2 id="get-alerts-title" class="section-title">Get an alert when {{ upper }} is back</h2>
        <AlertForm :data="data" :default-type="name" />
      </section>
    </template>

    <template v-else>
      <h1>We don't track that server type</h1>
      <p class="muted"><RouterLink to="/">See every server type on the live board.</RouterLink></p>
    </template>
  </div>
</template>

<style scoped>
.page { padding-block: var(--space-6) var(--space-8); display: grid; gap: var(--space-8); }
.head { display: grid; gap: var(--space-3); justify-items: start; }
.head > * { margin: 0; }
.eyebrow { font-size: var(--text-sm); color: var(--color-muted); }
.eyebrow a { color: inherit; }
h1 { font-size: var(--text-2xl); }
.specs { font-family: var(--font-mono); font-size: var(--text-lg); }
.section-title { font-size: var(--text-xl); margin-bottom: var(--space-3); }
.hint { margin: 0 0 var(--space-3); font-size: var(--text-sm); }
.stats { border-collapse: collapse; font-size: var(--text-sm); background: var(--card-bg); border: 1px solid var(--card-border); border-radius: var(--radius); }
.stats th, .stats td { padding: var(--space-2) var(--space-4); border-bottom: 1px solid var(--color-border); text-align: left; }
.stats thead th { color: var(--color-muted); font-weight: 500; }
.code { font-family: var(--font-mono); font-size: var(--text-xs); color: var(--color-muted); }
.get-alerts-section { scroll-margin-top: var(--space-4); }
.stale-note { margin: 0 0 var(--space-3); }
.stale-note:empty { margin: 0; }
</style>
