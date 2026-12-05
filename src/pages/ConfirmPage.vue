<script setup lang="ts">
import { useHead } from "@unhead/vue";
import { onMounted, ref, shallowRef } from "vue";
import { useRouter } from "vue-router";
import LinkBox from "../components/LinkBox.vue";
import { useConfirm } from "../composables/useConfirm";
import { dropFragment, readFragmentToken } from "../lib/fragment";

useHead({ title: "Confirm your alerts | ServerSnag", meta: [{ name: "robots", content: "noindex" }] });

const router = useRouter();
const token = ref<string | null>(null);
const ready = ref(false);
const flow = shallowRef<ReturnType<typeof useConfirm>>();

onMounted(() => {
  token.value = readFragmentToken(location.hash);
  if (token.value) {
    void dropFragment(router);
    flow.value = useConfirm(token.value);
  }
  ready.value = true;
});
</script>

<template>
  <div class="page-container page-container--sm page">
    <h1>Confirm your email alerts</h1>
    <template v-if="ready && flow">
      <template v-if="flow.state.value.kind === 'done'">
        <p class="lead">You're set. Save this link to change or stop your alerts:</p>
        <LinkBox :url="flow.state.value.manageUrl" />
      </template>
      <template v-else>
        <p class="lead muted">One click turns on alerts for this address.</p>
        <button type="button" class="btn btn--primary" :disabled="flow.state.value.kind === 'sending'" @click="flow.confirm()">
          {{ flow.state.value.kind === "sending" ? "Confirming…" : "Confirm alerts" }}
        </button>
        <p v-if="flow.state.value.kind === 'error'" class="error" role="alert">
          {{ flow.state.value.message }} <RouterLink to="/#get-alerts">Set up alerts again</RouterLink>
        </p>
      </template>
    </template>
    <p v-else-if="ready" class="error">This link is incomplete. Open the link from your email again.</p>
  </div>
</template>

<style scoped>
.page { padding-block: var(--space-8); display: grid; gap: var(--space-4); justify-items: start; }
.page > * { margin: 0; }
.lead { font-size: var(--text-lg); }
.linkbox { width: 100%; }
</style>
