<script setup lang="ts">
import type { AltchaWidgetElement } from "altcha";
import { onMounted, ref, watch } from "vue";
import { useRoute } from "vue-router";
import { useAlertSetup } from "../composables/useAlertSetup";
import { apiPrefix } from "../lib/api";
import { trackAltcha } from "../lib/altcha";
import { toggleWatch } from "../lib/alertSetup";
import type { AvailabilityResponse, Watch } from "../lib/types";
import ChannelPicker from "./ChannelPicker.vue";
import LinkBox from "./LinkBox.vue";
import PairPicker from "./PairPicker.vue";

const props = defineProps<{ data?: AvailabilityResponse; defaultType?: string }>();

const { meta, state, submit } = useAlertSetup();
const route = useRoute();
const form = ref<HTMLFormElement>();
const widget = ref<AltchaWidgetElement>();
const watches = ref<Watch[]>([]);
const channel = ref("");
const target = ref("");

// The widget touches the DOM on import, so it loads in the browser only.
onMounted(() => void import("altcha"));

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
    const w = { server_type: t, location: typeof location === "string" ? location : "*" };
    if (!watches.value.some((x) => x.server_type === w.server_type && x.location === w.location)) {
      watches.value = toggleWatch(watches.value, w);
    }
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
}
</script>

<template>
  <div class="card alert-form">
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
        <PairPicker v-model="watches" :data="data" :default-type="defaultType" />
      </div>
      <ChannelPicker v-if="meta.data.value" v-model:channel="channel" v-model:target="target" :channels="meta.data.value.channels" />
      <p v-else-if="meta.error.value" class="error">We can't reach ServerSnag right now. Try again in a minute.</p>
      <p v-else class="muted">Loading alert options…</p>
      <altcha-widget ref="widget" :challenge="`${apiPrefix}/altcha/challenge`" auto="onload" name="altcha"></altcha-widget>
      <p v-if="state.kind === 'error'" class="error" role="alert">{{ state.message }}</p>
      <button type="submit" class="btn btn--primary submit" :disabled="state.kind === 'submitting' || !watches.length || !meta.data.value">
        {{ state.kind === "submitting" ? "Turning on alerts…" : "Turn on alerts" }}
      </button>
      <p class="muted fine">Free. No account. Stop any time from the link we give you.</p>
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
