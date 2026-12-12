<script setup lang="ts">
import type { AltchaWidgetElement } from "altcha";
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { site } from "~/shared/site";
import { useAlertSetup } from "../composables/useAlertSetup";
import { apiPrefix } from "../lib/api";
import { trackAltcha } from "../lib/altcha";
import { channelLabels, addWatches } from "../lib/alertSetup";
import { track } from "../lib/analytics";
import { applyDraft, type SetupDraft } from "../lib/draft";
import { takeSetupDraft } from "../lib/fragment";
import { providerOf } from "../lib/providers";
import type { AvailabilityResponse, Watch } from "../lib/types";
import ChannelPicker from "./ChannelPicker.vue";
import LinkBox from "./LinkBox.vue";
import PairPicker from "./PairPicker.vue";

const props = defineProps<{ data?: AvailabilityResponse; provider: string; defaultType?: string }>();
const boards = computed(() => ({ [props.provider]: props.data }));

const { meta, state, submit } = useAlertSetup();
const route = useRoute();
const router = useRouter();
const form = ref<HTMLFormElement>();
const widget = ref<AltchaWidgetElement>();
const watches = ref<Watch[]>([]);
const channel = ref("");
const target = ref("");

// A setup link from an agent: held until the channels are known, applied once.
const notice = ref("");
const pending = ref<SetupDraft | null>(null);
const prefill = ref("");
const applied = ref(false);
const pickerKey = ref(0);

// The widget touches the DOM on import, so it loads in the browser only.
onMounted(() => {
  void import("altcha");
  const r = takeSetupDraft(router);
  // A setup link opens the page of the provider it was prepared for: this form
  // holds that provider's server types only, so any other draft is refused aloud.
  if (r.kind === "ok" && r.draft.watches.every((w) => providerOf(w) === props.provider)) pending.value = r.draft;
  else if (r.kind !== "none") notice.value = "That setup link couldn't be used, so the form is empty. Pick what to watch below.";
});

watch(
  () => [pending.value, meta.data.value?.channels] as const,
  ([draft, offered]) => {
    if (!draft || !offered) return;
    pending.value = null;
    const r = applyDraft(draft, offered);
    if ("notice" in r) {
      notice.value = r.notice;
      return;
    }
    channel.value = r.applied.channel;
    prefill.value = r.applied.target;
    watches.value = r.applied.watches;
    applied.value = true;
    pickerKey.value++;
    track("setup_link_opened", { channel: r.applied.channel, watches: r.applied.watches.length });
    void nextTick(() => document.getElementById("get-alerts")?.scrollIntoView({ block: "start" }));
  },
);

// What the person is about to trust: the live target, never a stale one.
function destination(): string {
  if (channel.value === "telegram") return "you'll open our bot and press Start";
  if (channel.value === "webpush") return "this browser";
  return target.value;
}

watch(
  () => meta.data.value?.channels,
  (cs) => {
    if (cs?.length && !cs.includes(channel.value)) channel.value = cs[0] ?? "";
  },
  { immediate: true },
);

// A board click or a type page pre-fills its pair.
watch(
  () => [route.query.type, route.query.location, props.defaultType] as const,
  ([type, location, fallback]) => {
    const t = typeof type === "string" ? type : fallback;
    if (!t) return;
    const w = { provider: props.provider, server_type: t, location: typeof location === "string" ? location : "*" };
    watches.value = addWatches(watches.value, [w]).watches;
  },
  { immediate: true },
);

// Each mounted widget (the form remounts after "Set up another alert") gets
// its own tracker; the payload never goes through FormData.
let proof: () => Promise<string> = async () => "";
watch(widget, (w) => {
  if (w) proof = trackAltcha(w);
});

async function onSubmit() {
  // Only our own fields: ALTCHA's required checkbox stays unchecked while it
  // solves, and proof() already waits for that solve.
  const fields = Array.from(form.value?.elements ?? []).filter((el) => !el.closest("altcha-widget")) as HTMLInputElement[];
  if (!fields.every((el) => el.reportValidity()) || !watches.value.length) return;
  const ok = await submit({ channel: channel.value, target: target.value, watches: watches.value, altcha: () => proof() });
  // A spent or stale proof cannot be reused: solve a fresh one on the next try.
  if (!ok) widget.value?.reset();
}

function again() {
  state.value = { kind: "editing" };
  watches.value = [];
  // The draft is spent: the next form starts empty, without its card.
  applied.value = false;
  prefill.value = "";
}
</script>

<template>
  <div class="card alert-form">
    <p v-if="notice" class="muted" role="status">{{ notice }}</p>
    <div v-if="applied && state.kind === 'editing'" class="draft-card" role="status">
      <p class="draft-card__title">A link prepared this alert. Alerts will go to:</p>
      <code class="draft-card__target">{{ channelLabels[channel] ?? channel }}: {{ destination() }}</code>
      <p class="draft-card__title">Check it is yours before you turn alerts on.</p>
    </div>
    <div v-if="state.kind === 'check_email'" class="result" role="status">
      <p class="result__title">Check your inbox. The link works for 24 hours.</p>
      <button type="button" class="btn" @click="again">Set up another alert</button>
    </div>

    <div v-else-if="state.kind === 'open_url'" class="result" role="status">
      <a class="btn btn--primary" :href="state.url" target="_blank" rel="noopener">Open Telegram to confirm</a>
      <p class="muted">Press Start in Telegram. The bot replies with the link to change or stop your alerts.</p>
    </div>

    <div v-else-if="state.kind === 'done'" class="result" role="status">
      <p class="result__title">You're set. Save this link to change or stop your alerts:</p>
      <LinkBox :url="state.manageUrl" />
      <template v-if="state.secret">
        <p class="result__title">Your signing secret. We show it once:</p>
        <code class="secret">{{ state.secret }}</code>
      </template>
      <button type="button" class="btn" @click="again">Set up another alert</button>
    </div>

    <form v-else ref="form" class="form" novalidate @submit.prevent="onSubmit">
      <div class="step">
        <p class="step__title">What should we watch?</p>
        <PairPicker v-model="watches" :provider="provider" :boards="boards" :default-type="defaultType" />
      </div>
      <ChannelPicker v-if="meta.data.value" :key="pickerKey" :prefill="prefill" v-model:channel="channel" v-model:target="target" :channels="meta.data.value.channels" />
      <p v-else-if="meta.error.value" class="error">We can't reach ServerSnag right now. Try again in a minute.</p>
      <p v-else class="muted">Loading alert options…</p>
      <altcha-widget ref="widget" :challenge="`${apiPrefix}/altcha/challenge`" auto="onload" name="altcha"></altcha-widget>
      <p v-if="state.kind === 'error'" class="error" role="alert">{{ state.message }}</p>
      <button type="submit" class="btn btn--primary submit" :disabled="state.kind === 'submitting' || !watches.length || !meta.data.value">
        {{ state.kind === "submitting" ? "Turning on alerts…" : "Turn on alerts" }}
      </button>
      <p v-if="data?.alert_note" class="muted fine">{{ data.alert_note }}</p>
      <p class="muted fine">
        Free. No account. Stop any time from the link we give you.
        <template v-if="site.legalPages">
          By turning on alerts you agree to the <RouterLink to="/terms/">terms</RouterLink>; the
          <RouterLink to="/privacy/">privacy page</RouterLink> says what we store.
        </template>
      </p>
    </form>
  </div>
</template>

<style scoped>
.alert-form { display: grid; gap: var(--space-5); }
.form, .result { display: grid; gap: var(--space-5); justify-items: start; }
.form > *, .result > * { width: 100%; }
.form > .btn, .result > .btn, .result > a.btn { width: auto; }
.step { display: grid; gap: var(--space-3); }
.step__title { font-weight: 600; font-size: var(--text-lg); margin: 0; }
.result__title { font-weight: 600; margin: 0; }
.draft-card { display: grid; gap: var(--space-2); padding: var(--space-4); border-radius: var(--radius); border: 1px solid var(--chip-on-border); background: var(--chip-on-bg); }
.draft-card__title { margin: 0; font-weight: 600; }
.draft-card__target { display: block; padding: var(--space-3); background: var(--color-surface-2); border-radius: var(--radius); font-size: var(--text-sm); overflow-wrap: anywhere; }
.secret { display: block; padding: var(--space-3); background: var(--color-surface-2); border-radius: var(--radius); font-size: var(--text-sm); overflow-wrap: anywhere; user-select: all; }
.fine { margin: 0; font-size: var(--text-sm); }
.submit { justify-self: start; }
altcha-widget {
  --altcha-border-radius: var(--radius);
  --altcha-border-color: var(--color-border-strong);
  --altcha-color-base: var(--color-surface);
  --altcha-color-base-content: var(--color-text);
  --altcha-color-primary: var(--color-brand);
  --altcha-color-primary-content: var(--color-on-brand);
  --altcha-color-success: var(--color-available);
  --altcha-color-error: var(--color-danger);
}
</style>
