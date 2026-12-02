<script setup lang="ts">
import { useHead } from "@unhead/vue";
import { site } from "~/shared/site";

useHead({
  title: "Privacy | ServerSnag",
  meta: [{ name: "description", content: "What ServerSnag stores to send your alerts, why, for how long, and how to delete it." }],
});

const { legal } = site;
</script>

<template>
  <article class="page-container page-container--sm prose">
    <h1>Privacy</h1>
    <p class="muted">ServerSnag stores only what it needs to send the alerts you ask for. There are no accounts, no passwords and no cookies.</p>

    <h2>What we store and why</h2>
    <ul>
      <li><strong>What you watch:</strong> the server types and locations you pick, so we know whom to alert.</li>
      <li>
        <strong>Where alerts go:</strong> your email address, Telegram chat ID, browser push subscription, or the ntfy, Discord,
        Slack or webhook URL you give us. We use it only to send alerts and the messages that set them up.
      </li>
      <li><strong>Delivery records:</strong> when we sent an alert, on which channel, and whether it arrived. They let us stop sending to an address that keeps failing.</li>
      <li>
        <strong>Request logs:</strong> for every request to our servers, the time, your IP address, the path requested (never the
        query string), the response and your browser's user agent. We use them to run the service and to investigate abuse.
      </li>
      <li>
        <strong>Site analytics:</strong> page views and the actions you take on this site, such as which alert channel you picked.
        They are counted without cookies and without any identifier stored on your device.
      </li>
    </ul>

    <h2>How long we keep it</h2>
    <ul>
      <li>Email and Telegram alerts you never confirm: 24 hours.</li>
      <li>Delivery records: 30 days.</li>
      <li>An address we stopped sending to after repeated failures: 30 days.</li>
      <li>Request logs, including IP addresses: 12 months.</li>
      <li>Everything else: until you stop your alerts with your manage link or any unsubscribe link. We delete it right away.</li>
      <li>Encrypted server backups roll over within 7 days.</li>
    </ul>

    <h2>Who else handles it</h2>
    <ul>
      <li>Hetzner Online GmbH hosts our server in Germany.</li>
      <li>GitHub hosts this website.</li>
      <li>Cloudflare passes requests to our server.</li>
      <li>PostHog, hosted in the EU, receives the site analytics.</li>
      <li>Our email provider delivers alert and confirmation emails.</li>
      <li>The channel you pick (Telegram, Discord, Slack, ntfy, or your browser's push service) receives each alert.</li>
    </ul>
    <p>We don't sell or share your data with anyone else, and we don't use it for marketing.</p>

    <h2>Your rights</h2>
    <p>
      You can see, change or delete your alerts at any time from your manage link. You can also ask us what we hold about you, have it
      corrected or deleted, and complain to your data protection authority. Write to
      <a :href="`mailto:${legal.privacyEmail}`">{{ legal.privacyEmail }}</a>.
    </p>

    <h2>Who we are</h2>
    <p>ServerSnag is run by {{ legal.name }} (registry code {{ legal.registryCode }}), {{ legal.addressLine }}.</p>
    <p class="muted">{{ site.disclaimer }}</p>
  </article>
</template>

<style scoped>
.prose { padding-block: var(--space-8); }
.prose h1 { margin-bottom: var(--space-4); }
.prose h2 { font-size: var(--text-lg); margin: var(--space-6) 0 var(--space-2); }
.prose ul { padding-left: 1.2em; display: grid; gap: var(--space-2); }
.prose p, .prose li { max-width: 68ch; }
</style>
