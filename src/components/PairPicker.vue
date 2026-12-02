<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { MAX_WATCHES, toggleWatch } from "../lib/alertSetup";
import type { AvailabilityResponse, Watch } from "../lib/types";

const props = defineProps<{ data?: AvailabilityResponse; defaultType?: string }>();
const watches = defineModel<Watch[]>({ required: true });

const type = ref(props.defaultType ?? "");
const location = ref("*");

const groups = computed(() => {
  const types = props.data?.server_types ?? [];
  return [
    { label: "Arm64", types: types.filter((t) => t.architecture === "arm") },
    { label: "x86", types: types.filter((t) => t.architecture !== "arm") },
  ].filter((g) => g.types.length);
});

const locations = computed(() => {
  const sold = new Set(props.data?.cells.filter((c) => c.server_type === type.value).map((c) => c.location));
  return (props.data?.locations ?? []).filter((l) => sold.has(l.name));
});

watch(
  () => props.data,
  (d) => {
    if (!type.value && d?.server_types[0]) type.value = d.server_types[0].name;
  },
  { immediate: true },
);
watch(type, () => (location.value = "*"));

const city = (code: string) => (code === "*" ? "any location" : (props.data?.locations.find((l) => l.name === code)?.city ?? code));
const has = (w: Watch) => watches.value.some((x) => x.server_type === w.server_type && x.location === w.location);
const full = computed(() => watches.value.length >= MAX_WATCHES);

function add() {
  const w = { server_type: type.value, location: location.value };
  if (w.server_type && !has(w)) watches.value = toggleWatch(watches.value, w);
}
</script>

<template>
  <div class="pairs">
    <div class="row">
      <label>
        <span>Server type</span>
        <select v-model="type" :disabled="!data">
          <optgroup v-for="g in groups" :key="g.label" :label="g.label">
            <option v-for="t in g.types" :key="t.name" :value="t.name">{{ t.name.toUpperCase() }}</option>
          </optgroup>
        </select>
      </label>
      <label>
        <span>Location</span>
        <select v-model="location" :disabled="!data">
          <option value="*">Any location</option>
          <option v-for="l in locations" :key="l.name" :value="l.name">{{ l.city }} ({{ l.name }})</option>
        </select>
      </label>
      <button type="button" class="btn" :disabled="!data || full" @click="add">Add</button>
    </div>
    <ul v-if="watches.length" class="chips" aria-label="Watching">
      <li v-for="w in watches" :key="`${w.server_type}@${w.location}`" class="chip">
        {{ w.server_type.toUpperCase() }} · {{ city(w.location) }}
        <button type="button" :aria-label="`Stop watching ${w.server_type.toUpperCase()} in ${city(w.location)}`" @click="watches = toggleWatch(watches, w)">×</button>
      </li>
    </ul>
    <p v-else class="muted hint">Add at least one server type.</p>
    <p v-if="full" class="muted hint">That's the limit: {{ MAX_WATCHES }} per alert.</p>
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
