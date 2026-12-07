<script setup lang="ts">
import { computed, ref } from "vue";
import { track } from "../lib/analytics";
import { consoleUrl, hcloudCommand, orderClaim } from "../lib/availability";
import type { LocationBody, ServerTypeBody } from "../lib/types";

// since: when Hetzner last reported the pair orderable, set while the board is stale.
const props = defineProps<{ type: ServerTypeBody; location: LocationBody; price: string; since?: string }>();

const name = computed(() => props.type.name.toUpperCase());
const command = computed(() => hcloudCommand(props.type.name, props.location.name));
const code = ref<HTMLElement>();
const copied = ref<"" | "done" | "manual">("");

async function copy() {
  try {
    await navigator.clipboard.writeText(command.value);
    copied.value = "done";
    track("hcloud_command_copied", { server_type: props.type.name, location: props.location.name });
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
    <h2>{{ name }} in {{ location.city }}</h2>
    <p class="muted">{{ orderClaim(name, location.city, price, since) }}</p>
    <a
      class="btn btn--primary"
      :href="consoleUrl(type.name, location.name)"
      target="_blank"
      rel="noopener"
      @click="track('console_link_clicked', { server_type: type.name, location: location.name })"
      >Create in Hetzner Console</a
    >
    <div class="cmd">
      <code ref="code">{{ command }}</code>
      <button type="button" class="btn" @click="copy">{{ copied === "done" ? "Copied" : "Copy hcloud command" }}</button>
    </div>
    <p v-if="copied === 'manual'" class="muted hint">Selected. Press Ctrl+C (⌘C on Mac) to copy.</p>
  </div>
</template>

<style scoped>
.actions { display: grid; gap: var(--space-3); justify-items: start; }
.actions h2 { font-size: var(--text-xl); }
.actions p { margin: 0; }
.cmd { display: grid; gap: var(--space-2); width: 100%; }
.cmd code { display: block; padding: var(--space-3); background: var(--color-surface-2); border-radius: var(--radius); font-size: var(--text-sm); overflow-wrap: anywhere; user-select: all; }
.cmd .btn { justify-self: start; }
.hint { font-size: var(--text-sm); }
</style>
