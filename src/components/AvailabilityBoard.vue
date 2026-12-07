<script setup lang="ts">
import { computed, ref } from "vue";
import { cellView, specsLine, type CellView } from "../lib/availability";
import type { AvailabilityResponse, CellBody, LocationBody, ServerTypeBody } from "../lib/types";
import CellActions from "./CellActions.vue";

const props = defineProps<{ data: AvailabilityResponse; now: Date }>();
const emit = defineEmits<{ watch: [type: string, location: string] }>();

interface Cell extends CellView {
  location: LocationBody;
  price: string;
}

const rows = computed(() => {
  const byPair = new Map<string, CellBody>();
  for (const c of props.data.cells) byPair.set(`${c.server_type}@${c.location}`, c);
  return props.data.server_types.map((type) => ({
    type,
    cells: props.data.locations.map((location): Cell => {
      const c = byPair.get(`${type.name}@${location.name}`);
      return { ...cellView(c, props.now, props.data.stale), location, price: c?.price_monthly ?? "" };
    }),
  }));
});

const dialog = ref<HTMLDialogElement>();
const picked = ref<{ type: ServerTypeBody; cell: Cell }>();

function open(type: ServerTypeBody, cell: Cell) {
  picked.value = { type, cell };
  dialog.value?.showModal();
}

function closeOnBackdrop(e: MouseEvent) {
  if (e.target === dialog.value) dialog.value?.close();
}
</script>

<template>
  <p class="legend muted">
    <template v-if="data.stale"><span class="pill pill--stale">2m ago</span> orderable at the last check · </template>
    <span class="pill">now</span> orderable · <span class="was">2h ago</span> last orderable ·
    <span class="none">–</span> not sold there. Pick a sold-out cell to get an alert.
  </p>
  <div class="board-wrap" role="region" aria-label="Availability by server type and location" tabindex="0">
    <table class="board">
      <thead>
        <tr>
          <th scope="col" class="corner">Server type</th>
          <th v-for="l in data.locations" :key="l.name" scope="col">
            <span class="city">{{ l.city }}</span>
            <span class="code">{{ l.name }}</span>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in rows" :key="row.type.name">
          <th scope="row">
            <RouterLink :to="`/types/${row.type.name}/`" class="type">{{ row.type.name.toUpperCase() }}</RouterLink>
            <span class="specs">{{ specsLine(row.type) }}</span>
          </th>
          <td v-for="c in row.cells" :key="c.location.name">
            <button
              v-if="c.kind === 'now'"
              type="button"
              class="pill"
              :class="{ 'pill--stale': data.stale }"
              :aria-label="
                data.stale
                  ? `${row.type.name.toUpperCase()} last reported orderable in ${c.location.city} ${c.label}, availability unknown: create it`
                  : `${row.type.name.toUpperCase()} orderable in ${c.location.city}: create it`
              "
              @click="open(row.type, c)"
            >
              {{ c.label }}
            </button>
            <button
              v-else-if="c.kind === 'was'"
              type="button"
              class="was"
              :title="`Get an alert when ${row.type.name.toUpperCase()} is back in ${c.location.city}`"
              :aria-label="`${row.type.name.toUpperCase()} sold out in ${c.location.city}, last orderable ${c.label}: get an alert`"
              @click="emit('watch', row.type.name, c.location.name)"
            >
              {{ c.label }}
            </button>
            <span v-else class="none" :aria-label="`${row.type.name.toUpperCase()} is not sold in ${c.location.city}`">–</span>
          </td>
        </tr>
      </tbody>
    </table>
  </div>

  <dialog ref="dialog" class="dialog" aria-labelledby="pick-title" @click="closeOnBackdrop" @close="picked = undefined">
    <CellActions
      v-if="picked"
      :type="picked.type"
      :location="picked.cell.location"
      :price="picked.cell.price"
      :since="data.stale ? picked.cell.label : undefined"
    />
    <form method="dialog"><button class="btn close">Close</button></form>
  </dialog>
</template>

<style scoped>
.legend { font-size: var(--text-sm); margin: 0 0 var(--space-3); }
.board-wrap { overflow-x: auto; border: 1px solid var(--card-border); border-radius: var(--radius); background: var(--card-bg); }
.board { border-collapse: collapse; width: 100%; font-size: var(--text-sm); }
.board th, .board td { padding: var(--space-2) var(--space-3); border-bottom: 1px solid var(--color-border); text-align: center; white-space: nowrap; }
.board tbody tr:last-child > * { border-bottom: 0; }
.board thead th { font-weight: 500; color: var(--color-muted); vertical-align: bottom; }
.board th[scope="row"], .board .corner { text-align: left; position: sticky; left: 0; background: var(--card-bg); z-index: 1; }
.city { display: block; color: var(--color-text); }
.code, .specs { display: block; font-family: var(--font-mono); font-size: var(--text-xs); color: var(--color-muted); font-weight: 400; }
.type { font-family: var(--font-mono); font-weight: 500; color: var(--color-text); text-decoration: none; }
.type:hover { color: var(--color-brand-text); text-decoration: underline; }
.pill, .was, .none { font: inherit; font-family: var(--font-mono); font-size: var(--text-xs); }
.pill {
  display: inline-flex; align-items: center; gap: 0.35em; padding: 0.15rem 0.55rem; border: 0; border-radius: var(--radius-pill);
  background: var(--cell-now-bg); color: var(--cell-now-text); font-weight: 600; cursor: pointer;
}
.pill::before { content: ""; width: 0.45em; height: 0.45em; border-radius: var(--radius-pill); background: var(--cell-dot); }
.pill--stale { background: var(--cell-stale-bg); color: var(--cell-stale-text); }
.pill--stale::before { background: var(--cell-stale-dot); }
.legend .pill { cursor: default; }
.was { background: none; border: 0; padding: 0.15rem 0.3rem; color: var(--cell-was-text); cursor: pointer; border-radius: var(--radius); }
button.was:hover { color: var(--color-brand-text); background: var(--color-brand-soft); }
.none { color: var(--cell-none-text); }
@media (max-width: 640px) { .specs { display: none; } }
.dialog { border: 1px solid var(--card-border); border-radius: var(--radius); background: var(--card-bg); color: var(--color-text); padding: var(--space-5); width: min(32rem, calc(100vw - 2rem)); }
.dialog::backdrop { background: color-mix(in srgb, var(--color-text) 35%, transparent); }
.close { margin-top: var(--space-4); }
</style>
