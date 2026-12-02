<script setup lang="ts">
import { ref } from "vue";

defineProps<{ url: string }>();
const copied = ref(false);

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    copied.value = true;
  } catch {
    copied.value = false;
  }
}
</script>

<template>
  <div class="linkbox">
    <code>{{ url }}</code>
    <div class="actions">
      <button type="button" class="btn" @click="copy(url)">{{ copied ? "Copied" : "Copy link" }}</button>
      <a class="btn" :href="url">Open it</a>
    </div>
  </div>
</template>

<style scoped>
.linkbox { display: grid; gap: var(--space-2); }
code { display: block; padding: var(--space-3); background: var(--color-surface-2); border-radius: var(--radius); font-size: var(--text-sm); overflow-wrap: anywhere; user-select: all; }
.actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
</style>
