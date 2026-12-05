<script setup lang="ts">
import { useHead } from "@unhead/vue";
import { onMounted, ref, shallowRef } from "vue";
import { useRouter } from "vue-router";
import { useUnsubscribe } from "../composables/useUnsubscribe";
import { dropFragment, readFragmentToken } from "../lib/fragment";

useHead({ title: "Stop your alerts | ServerSnag", meta: [{ name: "robots", content: "noindex" }] });

const router = useRouter();
const ready = ref(false);
const flow = shallowRef<ReturnType<typeof useUnsubscribe>>();

onMounted(() => {
  const token = readFragmentToken(location.hash);
  if (token) {
    void dropFragment(router);
    flow.value = useUnsubscribe(token);
  }
  ready.value = true;
});
</script>

<template>
  <div class="page-container page-container--sm page">
    <h1>Stop these alerts</h1>
    <template v-if="ready && flow">
      <p v-if="flow.state.value.kind === 'done'" class="lead" role="status">Done. You won't get any more alerts from ServerSnag.</p>
      <template v-else>
        <p class="muted">One click deletes these alerts and the address they go to.</p>
        <button type="button" class="btn btn--primary" :disabled="flow.state.value.kind === 'sending'" @click="flow.unsubscribe()">
          {{ flow.state.value.kind === "sending" ? "Stopping…" : "Stop alerts" }}
        </button>
        <p v-if="flow.state.value.kind === 'error'" class="error" role="alert">{{ flow.state.value.message }}</p>
      </template>
    </template>
    <p v-else-if="ready" class="error">This link is incomplete. Use "Manage or stop these alerts" in any alert email.</p>
  </div>
</template>

<style scoped>
.page { padding-block: var(--space-8); display: grid; gap: var(--space-4); justify-items: start; }
.page > * { margin: 0; }
.lead { font-size: var(--text-lg); }
</style>
