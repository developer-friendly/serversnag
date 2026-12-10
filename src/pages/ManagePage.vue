<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query";
import { useHead } from "@unhead/vue";
import { computed, onMounted, ref, watch } from "vue";
import { site } from "~/shared/site";
import { useRouter } from "vue-router";
import PairPicker from "../components/PairPicker.vue";
import { useBoards } from "../composables/useBoards";
import { track } from "../lib/analytics";
import { api, apiError, isUnauthorized } from "../lib/api";
import { dropFragment, readFragmentToken } from "../lib/fragment";
import { providersOf } from "../lib/providers";
import type { Watch } from "../lib/types";

useHead({ title: "Manage your alerts | ServerSnag", meta: [{ name: "robots", content: "noindex" }] });

interface Me {
  id: string;
  channel: string;
  target_label: string;
  status: "active" | "paused" | "pending" | "disabled";
  watches: Watch[];
}

const router = useRouter();
const storageKey = "serversnag-manage";
const token = ref<string | null>(null);
const ready = ref(false);

// The token arrives in the fragment once; sessionStorage keeps a reload working.
onMounted(() => {
  const fromLink = readFragmentToken(location.hash);
  try {
    if (fromLink) sessionStorage.setItem(storageKey, fromLink);
    token.value = fromLink ?? sessionStorage.getItem(storageKey);
  } catch {
    token.value = fromLink;
  }
  if (fromLink) void dropFragment(router);
  ready.value = true;
});

const qc = useQueryClient();
const auth = () => ({ headers: { Authorization: `Bearer ${token.value}` } });
const me = useQuery({
  queryKey: ["me", token],
  queryFn: () => api.get("subscriptions/me", auth()).json<Me>(),
  enabled: () => !!token.value,
  retry: false,
});
const draft = ref<Watch[]>([]);
const pickerProvider = ref(site.defaultProvider);
// One board per provider the draft watches, plus the picker's.
const { boards, untracked } = useBoards(() => providersOf(draft.value, pickerProvider.value));

watch(
  () => me.data.value?.watches,
  (ws) => (draft.value = ws ? [...ws] : []),
  { immediate: true },
);
const changed = computed(() => JSON.stringify(draft.value) !== JSON.stringify(me.data.value?.watches ?? []));

const busy = ref(false);
const notice = ref("");
const failure = ref("");
const deleted = ref(false);

async function run(action: () => Promise<void>) {
  busy.value = true;
  notice.value = failure.value = "";
  try {
    await action();
  } catch (err) {
    failure.value = await apiError(err);
  } finally {
    busy.value = false;
  }
}

const patch = (body: { watches?: Watch[]; paused?: boolean }) =>
  run(async () => {
    qc.setQueryData(["me", token], await api.patch("subscriptions/me", { ...auth(), json: body }).json<Me>());
    notice.value = "Saved.";
    if (body.paused !== undefined) track(body.paused ? "alerts_paused" : "alerts_resumed");
  });

const sendTest = () =>
  run(async () => {
    await api.post("subscriptions/me/test", { ...auth(), timeout: 20_000 });
    notice.value = "Test alert sent. It should arrive within seconds.";
    track("test_alert_sent", { channel: me.data.value?.channel ?? "" });
  });

const remove = () => {
  if (!confirm("Stop all these alerts? This can't be undone.")) return;
  return run(async () => {
    await api.delete("subscriptions/me", auth());
    try {
      sessionStorage.removeItem(storageKey);
    } catch {
      // Storage blocked: nothing was stored either.
    }
    deleted.value = true;
    track("alerts_stopped");
  });
};

const statusLine = computed(() => {
  const m = me.data.value;
  if (!m) return "";
  switch (m.status) {
    case "active":
      return `Alerts on, going to ${m.target_label}.`;
    case "paused":
      return `Paused. Nothing goes to ${m.target_label} until you resume.`;
    case "pending":
      return `Waiting for you to confirm ${m.target_label}.`;
    default:
      return `Stopped: deliveries to ${m.target_label} kept failing. Check it still works, then resume.`;
  }
});
</script>

<template>
  <div class="page-container page-container--md page">
    <h1>Your alerts</h1>

    <p v-if="!ready" class="muted">Loading…</p>
    <p v-else-if="deleted" class="lead" role="status">Done. You won't get any more alerts from ServerSnag.</p>
    <p v-else-if="!token" class="error">Open the manage link you got when you set up alerts, or the one in any alert.</p>
    <template v-else-if="me.data.value">
      <p class="lead" role="status">{{ statusLine }}</p>

      <div class="actions">
        <button
          v-if="me.data.value.status === 'active' || me.data.value.status === 'paused'"
          type="button"
          class="btn btn--primary"
          :disabled="busy"
          @click="sendTest"
        >
          Send a test alert
        </button>
        <button v-if="me.data.value.status === 'active'" type="button" class="btn" :disabled="busy" @click="patch({ paused: true })">Pause</button>
        <button v-if="me.data.value.status === 'paused'" type="button" class="btn" :disabled="busy" @click="patch({ paused: false })">Resume</button>
        <button v-if="me.data.value.status === 'disabled'" type="button" class="btn btn--primary" :disabled="busy" @click="patch({ paused: false })">
          Resume alerts
        </button>
      </div>
      <p v-if="notice" class="notice" role="status">{{ notice }}</p>
      <p v-if="failure" class="error" role="alert">{{ failure }}</p>

      <section class="card watching" aria-labelledby="watching-title">
        <h2 id="watching-title">What we watch</h2>
        <PairPicker
          v-model="draft"
          v-model:provider="pickerProvider"
          :boards="boards"
          :providers="site.providers"
          :untracked="untracked.includes(pickerProvider)"
        />
        <button type="button" class="btn btn--primary" :disabled="busy || !changed || !draft.length" @click="patch({ watches: draft })">Save changes</button>
      </section>

      <section class="danger" aria-labelledby="stop-title">
        <h2 id="stop-title">Stop everything</h2>
        <p class="muted">Deletes these alerts and the address they go to.</p>
        <button type="button" class="btn btn--danger" :disabled="busy" @click="remove">Stop all alerts</button>
      </section>
    </template>
    <p v-else-if="me.isPending.value" class="muted">Loading your alerts…</p>
    <p v-else-if="isUnauthorized(me.error.value)" class="error">
      This link is no longer valid. <RouterLink to="/#get-alerts">Set up alerts again</RouterLink>
    </p>
    <p v-else-if="me.isError.value" class="error">
      We couldn't load your alerts. <button type="button" class="btn" @click="me.refetch()">Try again</button>
    </p>
  </div>
</template>

<style scoped>
.page { padding-block: var(--space-8); display: grid; gap: var(--space-5); }
.page > p, h1 { margin: 0; }
.lead { font-size: var(--text-lg); font-weight: 500; }
.actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
.notice { margin: 0; color: var(--color-brand-text); background: var(--color-brand-soft); border-radius: var(--radius); padding: var(--space-3); }
.watching { display: grid; gap: var(--space-4); justify-items: start; }
.watching > * { margin: 0; }
.watching h2, .danger h2 { font-size: var(--text-lg); }
.danger { display: grid; gap: var(--space-2); justify-items: start; padding-top: var(--space-4); border-top: 1px solid var(--color-border); }
.danger > * { margin: 0; }
.btn--danger { color: var(--color-danger); border-color: var(--color-danger); }
</style>
