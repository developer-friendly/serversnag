<script setup lang="ts">
import { onMounted, ref, watchEffect } from "vue";
import { channelLabels, randomTopic } from "../lib/alertSetup";
import { seedFields } from "../lib/draft";

const props = defineProps<{ channels: string[]; prefill?: string }>();
const channel = defineModel<string>("channel", { required: true });
const target = defineModel<string>("target", { required: true });

// A setup link's target seeds the field its channel owns.
const seed = seedFields(channel.value, props.prefill ?? "");
const email = ref(seed.email);
const url = ref(seed.url);
const ntfyServer = ref(seed.ntfyServer || "https://ntfy.sh");
const ntfyTopic = ref(seed.ntfyTopic);
onMounted(() => {
  if (!ntfyTopic.value) ntfyTopic.value = randomTopic();
});

watchEffect(() => {
  switch (channel.value) {
    case "email":
      target.value = email.value.trim();
      break;
    case "ntfy":
      target.value = `${ntfyServer.value.trim().replace(/\/+$/, "")}/${ntfyTopic.value.trim()}`;
      break;
    case "discord":
    case "slack":
    case "webhook":
      target.value = url.value.trim();
      break;
    default:
      target.value = "";
  }
});

const placeholders: Record<string, string> = {
  discord: "https://discord.com/api/webhooks/…",
  slack: "https://hooks.slack.com/services/…",
  webhook: "https://example.com/hooks/serversnag",
};
</script>

<template>
  <fieldset class="channels">
    <legend>Where should we ping you?</legend>
    <div class="options" role="radiogroup">
      <label v-for="c in channels" :key="c" class="option" :class="{ 'option--on': channel === c }">
        <input v-model="channel" type="radio" name="channel" :value="c" class="visually-hidden" />
        {{ channelLabels[c] ?? c }}
      </label>
    </div>

    <p v-if="channel === 'telegram'" class="muted hint">After you submit, open Telegram and press Start. That's all.</p>
    <template v-else-if="channel === 'webpush'">
      <p class="muted hint">Your browser asks for permission when you submit.</p>
      <p class="muted hint">On iPhone and iPad this only works from the Home Screen: tap Share, then Add to Home Screen, and set up your alert there.</p>
    </template>
    <label v-else-if="channel === 'email'" class="field">
      <span>Email address</span>
      <input v-model="email" type="email" autocomplete="email" required placeholder="you@example.com" />
    </label>
    <template v-else-if="channel === 'ntfy'">
      <div class="ntfy">
        <label class="field">
          <span>ntfy server</span>
          <input v-model="ntfyServer" type="url" required />
        </label>
        <label class="field">
          <span>Topic</span>
          <input v-model="ntfyTopic" type="text" required pattern="[A-Za-z0-9_-]{1,64}" />
        </label>
      </div>
      <p class="muted hint">Subscribe to this topic in the ntfy app. Anyone who knows a topic can read it, so keep the random name.</p>
    </template>
    <label v-else class="field">
      <span>{{ channel === "webhook" ? "Your HTTPS endpoint" : `${channelLabels[channel]} webhook URL` }}</span>
      <input v-model="url" type="url" required :placeholder="placeholders[channel]" />
      <span v-if="channel === 'webhook'" class="muted hint">We sign every request. You'll see the secret once.</span>
      <span v-else class="muted hint">We post a test message there before turning alerts on.</span>
    </label>
  </fieldset>
</template>

<style scoped>
.channels { border: 0; margin: 0; padding: 0; display: grid; gap: var(--space-3); min-width: 0; }
legend { font-weight: 600; font-size: var(--text-lg); margin-bottom: var(--space-3); padding: 0; }
.options { display: flex; flex-wrap: wrap; gap: var(--space-2); }
.option { padding: 0.45rem 0.85rem; border-radius: var(--radius-pill); border: 1px solid var(--chip-border); background: var(--chip-bg); cursor: pointer; font-size: var(--text-sm); font-weight: 500; }
.option--on { background: var(--chip-on-bg); border-color: var(--chip-on-border); color: var(--chip-on-text); }
.option:has(input:focus-visible) { outline: 2px solid var(--color-focus); outline-offset: 2px; }
.field { display: grid; gap: var(--space-1); font-size: var(--text-sm); font-weight: 500; }
.field input { font: inherit; font-weight: 400; padding: 0.6rem 0.75rem; border-radius: var(--radius); border: 1px solid var(--input-border); background: var(--input-bg); color: var(--color-text); width: 100%; }
.ntfy { display: grid; gap: var(--space-3); grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); }
.hint { margin: 0; font-size: var(--text-sm); font-weight: 400; }
</style>
