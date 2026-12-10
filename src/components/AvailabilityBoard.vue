<script setup lang="ts">
import { computed, ref } from "vue";
import { site } from "~/shared/site";
import { cellClass, cellLook, legendEntries } from "../lib/availability";
import { pairIndex, placeOf, visibleGroups } from "../lib/board";
import { providerById } from "../lib/providers";
import type { AvailabilityResponse, CellBody, LocationBody, RowBody } from "../lib/types";
import BoardTable from "./BoardTable.vue";
import CellActions from "./CellActions.vue";

// The board as the API sent it: groups top to bottom, rows in their order.
const props = defineProps<{ data: AvailabilityResponse; now: Date; provider: string }>();
const emit = defineEmits<{ watch: [type: string, location: string] }>();

// An id the site does not list reads with the default provider's words.
const words = computed(() => providerById(props.provider) ?? providerById(site.defaultProvider)!);
const providerName = computed(() => props.data.provider_name ?? words.value.label);
const groups = computed(() => props.data.groups ?? []);
const idx = computed(() => pairIndex(props.data.cells));
const legend = computed(() => legendEntries(props.data.cells, providerName.value, !!props.data.stale));

// The controls show only when there is more than one group to pick from.
const controls = computed(() => groups.value.length > 1);
const range = ref("");
const orderableOnly = ref(false);
const chips = computed(() => [
  { id: "", label: "All", count: groups.value.reduce((n, g) => n + g.rows.length, 0) },
  ...groups.value.map((g) => ({ id: g.id, label: g.name, count: g.rows.length })),
]);
// A range the board no longer sends reads as All.
const current = computed(() => (groups.value.some((g) => g.id === range.value) ? range.value : ""));
const only = computed(() => controls.value && orderableOnly.value);
const shown = computed(() => visibleGroups(groups.value, controls.value ? current.value : "", only.value));

const dialog = ref<HTMLDialogElement>();
// Taken at the click, so a live update does not rewrite the panel being read.
const picked = ref<{ cell: CellBody; row: RowBody; location: LocationBody; label: string; stale: boolean }>();

function order(cell: CellBody, row: RowBody) {
  const location = placeOf(props.data, cell.location);
  picked.value = { cell, row, location, label: cellLook(cell, props.now).label, stale: !!props.data.stale };
  dialog.value?.showModal();
}

function watchFromPanel(type: string, location: string) {
  dialog.value?.close();
  emit("watch", type, location);
}

function closeOnBackdrop(e: MouseEvent) {
  if (e.target === dialog.value) dialog.value?.close();
}
</script>

<template>
  <div v-if="controls" class="controls">
    <div role="group" aria-label="Range" class="ranges">
      <button
        v-for="c in chips"
        :key="c.id"
        type="button"
        class="range"
        :aria-pressed="c.id === current ? 'true' : 'false'"
        @click="range = c.id"
      >
        {{ c.label }} <span class="count">{{ c.count }}</span>
      </button>
    </div>
    <label class="only"><input v-model="orderableOnly" type="checkbox" /> Orderable only</label>
  </div>
  <p class="legend muted">
    <template v-for="(e, i) in legend" :key="e.kind"><template v-if="i > 0"> · </template><span :class="cellClass[e.kind]">{{ e.sample }}</span> {{ e.text }}</template>. Pick a sold-out cell to get an alert.
  </p>
  <p v-if="only && !shown.length" class="empty muted" role="status">Nothing here is orderable right now. Pick a sold-out cell to get an alert.</p>
  <BoardTable
    v-for="g in shown"
    :key="g.id"
    :group="g"
    :data="data"
    :idx="idx"
    :now="now"
    :provider="words"
    :provider-name="providerName"
    @order="order"
    @watch="(type, location) => emit('watch', type, location)"
  />

  <dialog ref="dialog" class="dialog" aria-labelledby="pick-title" @click="closeOnBackdrop" @close="picked = undefined">
    <CellActions
      v-if="picked"
      :cell="picked.cell"
      :row="picked.row"
      :location="picked.location"
      :data="data"
      :label="picked.label"
      :stale="picked.stale"
      :provider="words"
      :provider-name="providerName"
      @watch="watchFromPanel"
    />
    <form method="dialog"><button class="btn close">Close</button></form>
  </dialog>
</template>

<style scoped src="../styles/cells.css"></style>
<style scoped>
.controls { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); margin-bottom: var(--space-3); }
/* A group for assistive technology only: the chips stay items of the row above. */
.ranges { display: contents; }
.range {
  display: inline-flex; align-items: baseline; gap: var(--space-2); min-height: 2.25rem; padding: 0.35rem 0.85rem;
  border-radius: var(--radius-pill); border: 1px solid var(--chip-border); background: var(--chip-bg); color: var(--color-text);
  font: 500 var(--text-sm) var(--font-sans); cursor: pointer;
}
.range[aria-pressed="true"] { background: var(--chip-on-bg); border-color: var(--chip-on-border); color: var(--chip-on-text); }
.count { font-family: var(--font-mono); font-size: var(--text-xs); }
.range[aria-pressed="false"] .count { color: var(--color-muted); }
.only { display: inline-flex; align-items: center; gap: var(--space-2); min-height: 2.25rem; margin-left: var(--space-2); font-size: var(--text-sm); cursor: pointer; }
.only input { width: 1rem; height: 1rem; margin: 0; accent-color: var(--color-brand); }
.legend { font-size: var(--text-sm); margin: 0 0 var(--space-3); }
.legend .pill, .legend .lead { cursor: default; }
.empty { margin: 0; padding: var(--space-5); border: 1px solid var(--card-border); border-radius: var(--radius); background: var(--card-bg); }
.dialog { border: 1px solid var(--card-border); border-radius: var(--radius); background: var(--card-bg); color: var(--color-text); padding: var(--space-5); width: min(32rem, calc(100vw - 2rem)); }
.dialog::backdrop { background: color-mix(in srgb, var(--color-text) 35%, transparent); }
.close { margin-top: var(--space-4); }
</style>
