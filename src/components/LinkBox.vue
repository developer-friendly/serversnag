<script setup lang="ts">
import { ref } from "vue";
import { copyText } from "../lib/copy";

const props = withDefaults(defineProps<{ url: string; label?: string; open?: boolean }>(), {
  label: "Copy link",
  open: true,
});
const copied = ref(false);

async function copy() {
  copied.value = await copyText(props.url);
}
</script>

<template>
  <div class="linkbox">
    <code>{{ url }}</code>
    <div class="actions">
      <button type="button" class="btn" @click="copy">{{ copied ? "Copied" : label }}</button>
      <span class="visually-hidden" role="status">{{ copied ? "Copied" : "" }}</span>
      <a v-if="open" class="btn" :href="url">Open it</a>
    </div>
  </div>
</template>

<style scoped>
.linkbox { display: grid; gap: var(--space-2); }
code { display: block; padding: var(--space-3); background: var(--color-surface-2); border-radius: var(--radius); font-size: var(--text-sm); overflow-wrap: anywhere; user-select: all; }
.actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
