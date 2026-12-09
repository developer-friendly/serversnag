<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { site, type ProviderSite } from "~/shared/site";
import { MAX_WATCHES, addWatches, stopWatchingLabel, toggleWatch, watchesFor, watchLabel } from "../lib/alertSetup";
import { findRow, pairIndex, rowLocations } from "../lib/board";
import { providerById, providerOf } from "../lib/providers";
import type { AvailabilityResponse, Watch } from "../lib/types";

const props = defineProps<{
  boards: Record<string, AvailabilityResponse | undefined>;
  defaultType?: string;
  providers?: readonly ProviderSite[];
  /** The API does not track the chosen provider. */
  untracked?: boolean;
}>();
const watches = defineModel<Watch[]>({ required: true });
const provider = defineModel<string>("provider", { default: site.defaultProvider });

const type = ref("");
const location = ref("*");
const overflow = ref(false);

const copy = computed(() => providerById(provider.value) ?? site.providers[0]!);
const board = computed(() => props.boards[provider.value]);
// The API's groups, as sent: nothing is derived without them.
const groups = computed(() => board.value?.groups ?? []);
const row = computed(() => (board.value && type.value ? findRow(board.value, type.value) : undefined));
const locations = computed(() => (board.value && row.value ? rowLocations(board.value, row.value) : []));

// A provider switch leaves the old provider's plan code behind.
watch(provider, () => (type.value = ""));
// Settle on a row once the board has some: the page's plan code, else the first row.
watch(
  [board, provider],
  ([b]) => {
    if (!b?.groups?.length || (type.value && findRow(b, type.value))) return;
    const wanted = props.defaultType ? findRow(b, props.defaultType) : undefined;
    type.value = (wanted ?? b.groups[0]?.rows[0])?.server_types[0] ?? "";
  },
  { immediate: true },
);
watch([type, provider], () => {
  location.value = "*";
  overflow.value = false;
});

// A live update can drop the chosen place from the row: fall back to "any" so Add still works.
watch(locations, (ls) => {
  if (location.value !== "*" && !ls.some((l) => l.name === location.value)) location.value = "*";
});

const full = computed(() => watches.value.length >= MAX_WATCHES);
const limit = computed(() => full.value || overflow.value);

function add() {
  if (!board.value || !row.value) return;
  const adds = watchesFor(row.value, location.value, provider.value, pairIndex(board.value.cells));
  const r = addWatches(watches.value, adds);
  watches.value = r.watches;
  overflow.value = r.overflow;
}

const boardOf = (w: Watch) => props.boards[providerOf(w)];
const placeWord = (w: Watch) => providerById(providerOf(w))?.place ?? "location";
const label = (w: Watch) => watchLabel(w, boardOf(w), placeWord(w));
const stopLabel = (w: Watch) => stopWatchingLabel(w, boardOf(w), placeWord(w));
const keyOf = (w: Watch) => `${providerOf(w)}:${w.server_type}@${w.location}`;
function remove(w: Watch) {
  overflow.value = false;
  watches.value = toggleWatch(watches.value, w);
}
</script>

<template>
  <div class="pairs">
    <div class="row">
      <label v-if="providers && providers.length > 1">
        <span>Provider</span>
        <select v-model="provider">
          <option v-for="p in providers" :key="p.id" :value="p.id">{{ p.label }}</option>
        </select>
      </label>
      <label>
        <span>{{ copy.thing }}</span>
        <select v-model="type" :disabled="!groups.length">
          <template v-for="g in groups" :key="g.id">
            <optgroup v-if="g.name" :label="g.name">
              <option v-for="r in g.rows" :key="r.server_types[0]" :value="r.server_types[0]">{{ r.name }}</option>
            </optgroup>
            <template v-else>
              <option v-for="r in g.rows" :key="r.server_types[0]" :value="r.server_types[0]">{{ r.name }}</option>
            </template>
          </template>
        </select>
      </label>
      <label>
        <span>{{ copy.place.charAt(0).toUpperCase() + copy.place.slice(1) }}</span>
        <select v-model="location" :disabled="!groups.length">
          <option value="*">Any {{ copy.place }}</option>
          <option v-for="l in locations" :key="l.name" :value="l.name">{{ l.city }} ({{ l.name }})</option>
        </select>
      </label>
      <button type="button" class="btn" :disabled="!row || full" :aria-describedby="limit ? 'pairs-limit' : undefined" @click="add">Add</button>
    </div>
    <p v-if="untracked" class="muted hint">This ServerSnag does not track {{ copy.label }}.</p>
    <ul v-if="watches.length" class="chips" aria-label="Watching">
      <li v-for="w in watches" :key="keyOf(w)" class="chip">
        {{ label(w) }}
        <button type="button" :aria-label="stopLabel(w)" @click="remove(w)">×</button>
      </li>
    </ul>
    <p v-else class="muted hint">Add at least one {{ copy.thing.toLowerCase() }}.</p>
    <p v-if="limit" id="pairs-limit" class="muted hint">That's the limit: {{ MAX_WATCHES }} per alert.</p>
  </div>
</template>

<style scoped>
.pairs { display: grid; gap: var(--space-3); }
.row { display: flex; flex-wrap: wrap; gap: var(--space-3); align-items: end; }
label { display: grid; gap: var(--space-1); font-size: var(--text-sm); font-weight: 500; }
select { font: inherit; font-family: var(--font-mono); padding: 0.55rem 0.7rem; border-radius: var(--radius); border: 1px solid var(--input-border); background: var(--input-bg); color: var(--color-text); min-width: 10rem; }
.chips { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: var(--space-2); }
.chip { display: inline-flex; align-items: center; gap: var(--space-2); padding: 0.25rem 0.35rem 0.25rem 0.7rem; border-radius: var(--radius-pill); background: var(--chip-on-bg); border: 1px solid var(--chip-on-border); color: var(--chip-on-text); font-family: var(--font-mono); font-size: var(--text-sm); }
.chip button { border: 0; background: none; color: inherit; font-size: 1.1em; line-height: 1; cursor: pointer; padding: 0 0.3rem; border-radius: var(--radius-pill); }
.hint { margin: 0; font-size: var(--text-sm); }
</style>
