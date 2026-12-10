<script setup lang="ts">
import { computed, ref } from "vue";
import type { ProviderSite } from "~/shared/site";
import { track } from "../lib/analytics";
import { orderSentence } from "../lib/availability";
import type { AvailabilityResponse, CellBody, LocationBody, RowBody } from "../lib/types";

// label: the cell as the board shows it, read as when it was last orderable
// (unconfirmed) or as its lead time (later). label and stale are taken when the
// panel opens, so the sentence does not change while it is read.
const props = defineProps<{
  cell: CellBody;
  row: RowBody;
  location: LocationBody;
  data: AvailabilityResponse;
  label: string;
  stale: boolean;
  provider: ProviderSite;
  providerName: string;
}>();
const emit = defineEmits<{ watch: [type: string, location: string] }>();

const later = computed(() => props.cell.state === "later");
const sentence = computed(() =>
  props.cell.state
    ? orderSentence({
        provider: props.providerName,
        name: props.row.name,
        city: props.location.city,
        price: props.cell.price_label ?? "",
        state: props.cell.state,
        lead: props.label,
        since: props.label,
        stale: props.stale,
        phrases: props.provider.order,
      })
    : "",
);
const orderLabel = computed(() => props.data.order_label ?? props.provider.label);
const where = computed(() => ({ server_type: props.cell.server_type, location: props.location.name, provider: props.provider.id }));

const code = ref<HTMLElement>();
const copied = ref<"" | "done" | "manual">("");

async function copy() {
  try {
    await navigator.clipboard.writeText(props.cell.command ?? "");
    copied.value = "done";
    track("hcloud_command_copied", where.value);
  } catch {
    // No clipboard access (http, old browser, denied): select the text instead.
    const range = document.createRange();
    if (code.value) range.selectNodeContents(code.value);
    getSelection()?.removeAllRanges();
    getSelection()?.addRange(range);
    copied.value = "manual";
  }
}
</script>

<template>
  <div class="actions">
    <h2 id="pick-title">{{ row.name }} in {{ location.city }}</h2>
    <p v-if="sentence" class="muted">{{ sentence }}</p>
    <div class="buttons">
      <button v-if="later" type="button" class="btn btn--primary" @click="emit('watch', cell.server_type, cell.location)">
        Get an alert when it's in stock
      </button>
      <a
        v-if="cell.order_url"
        :class="later ? 'btn' : 'btn btn--primary'"
        :href="cell.order_url"
        target="_blank"
        rel="noopener"
        @click="track('console_link_clicked', where)"
        >{{ orderLabel }}</a
      >
    </div>
    <p v-if="data.price_note" class="muted small">Plan {{ cell.server_type }}. {{ data.price_note }}</p>
    <div v-if="cell.command" class="cmd">
      <code ref="code">{{ cell.command }}</code>
      <button type="button" class="btn" @click="copy">{{ copied === "done" ? "Copied" : "Copy hcloud command" }}</button>
    </div>
    <p v-if="copied === 'manual'" class="muted hint">Selected. Press Ctrl+C (⌘C on Mac) to copy.</p>
  </div>
</template>

<style scoped>
.actions { display: grid; gap: var(--space-3); justify-items: start; }
.actions h2 { font-size: var(--text-xl); }
.actions p { margin: 0; }
.buttons { display: flex; flex-wrap: wrap; gap: var(--space-2); }
.cmd { display: grid; gap: var(--space-2); width: 100%; }
.cmd code { display: block; padding: var(--space-3); background: var(--color-surface-2); border-radius: var(--radius); font-size: var(--text-sm); overflow-wrap: anywhere; user-select: all; }
.cmd .btn { justify-self: start; }
.hint, .small { font-size: var(--text-sm); }
</style>
