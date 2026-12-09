<script setup lang="ts">
import { computed } from "vue";
import type { ProviderSite } from "~/shared/site";
import { cellAria, cellClass, cellLook, type CellLook } from "../lib/availability";
import { placeOf, rowCell } from "../lib/board";
import type { AvailabilityResponse, CellBody, GroupBody, RowBody } from "../lib/types";

// One group of the board, drawn as the API sent it.
const props = defineProps<{
  group: GroupBody;
  data: AvailabilityResponse;
  idx: Map<string, CellBody>;
  now: Date;
  provider: ProviderSite;
  providerName: string;
}>();
const emit = defineEmits<{ order: [cell: CellBody, row: RowBody]; watch: [type: string, location: string] }>();

const places = computed(() => props.group.locations.map((code) => placeOf(props.data, code)));
const region = computed(() => `${props.group.name ? `${props.group.name} availability` : "Availability"} by ${props.provider.thing.toLowerCase()} and ${props.provider.place}`);

const rows = computed(() =>
  props.group.rows.map((row) => ({
    row,
    cells: places.value.map((place) => {
      const cell = rowCell(row, place.name, props.idx);
      const look = cellLook(cell, props.now);
      const words = { providerName: props.providerName, ariaOrder: props.provider.order.aria, stale: !!props.data.stale };
      return { place, cell, look, aria: cellAria(row.name, place.city, look, cell, words) };
    }),
  })),
);

function act(cell: CellBody | undefined, look: CellLook, row: RowBody) {
  if (!cell) return;
  if (look.action === "order") emit("order", cell, row);
  else if (look.action === "watch") emit("watch", cell.server_type, cell.location);
}
</script>

<template>
  <div class="group">
    <div v-if="group.name" class="group-head">
      <h3>{{ group.name }}</h3>
      <span v-if="group.summary" class="muted summary">{{ group.summary }}</span>
    </div>
    <div class="board-wrap" role="region" :aria-label="region" tabindex="0">
      <table class="board">
        <thead>
          <tr>
            <th scope="col" class="corner">{{ provider.thing }}</th>
            <th v-if="group.priced" scope="col" class="price">Per month</th>
            <th v-for="l in places" :key="l.name" scope="col">
              <span class="city">{{ l.city }}</span>
              <span class="code">{{ l.name }}</span>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.row.server_types.join(' ')">
            <th scope="row">
              <RouterLink v-if="provider.rowPages" :to="`/types/${r.row.server_types[0]}/`" class="type">{{ r.row.name }}</RouterLink>
              <span v-else class="type">{{ r.row.name }}</span>
              <span class="specs">{{ r.row.specs }}</span>
            </th>
            <td v-if="group.priced" class="price">{{ r.row.price }}</td>
            <td v-for="c in r.cells" :key="c.place.name">
              <button
                v-if="c.look.action !== 'none'"
                type="button"
                :class="cellClass[c.look.kind]"
                :title="c.look.action === 'watch' ? `Get an alert when ${r.row.name} is back in ${c.place.city}` : undefined"
                :aria-label="c.aria"
                @click="act(c.cell, c.look, r.row)"
              >
                {{ c.look.label }}
              </button>
              <span v-else class="none" :aria-label="c.aria">–</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped src="../styles/cells.css"></style>
<style scoped>
.group + .group { margin-top: var(--space-6); }
.group-head { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-1) var(--space-3); margin-bottom: var(--space-2); }
.group-head h3 { font-size: var(--text-lg); }
.summary { font-size: var(--text-sm); }
.board-wrap { overflow-x: auto; border: 1px solid var(--card-border); border-radius: var(--radius); background: var(--card-bg); }
.board { border-collapse: collapse; width: 100%; font-size: var(--text-sm); }
.board th, .board td { padding: var(--space-2) var(--space-3); border-bottom: 1px solid var(--color-border); text-align: center; white-space: nowrap; }
.board tbody tr:last-child > * { border-bottom: 0; }
.board thead th { font-weight: 500; color: var(--color-muted); vertical-align: bottom; }
.board th[scope="row"], .board .corner { text-align: left; position: sticky; left: 0; background: var(--card-bg); z-index: 1; }
.board .price { text-align: right; }
.board td.price { font-family: var(--font-mono); }
.city { display: block; color: var(--color-text); }
.code, .specs { display: block; font-family: var(--font-mono); font-size: var(--text-xs); color: var(--color-muted); font-weight: 400; }
.type { font-family: var(--font-mono); font-weight: 500; color: var(--color-text); text-decoration: none; }
a.type:hover { color: var(--color-brand-text); text-decoration: underline; }
.specs { max-width: 42ch; white-space: normal; }
@media (max-width: 640px) { .specs { display: none; } }
</style>
