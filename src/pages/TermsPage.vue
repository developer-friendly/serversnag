<script setup lang="ts">
import { useHead } from "@unhead/vue";
import { site } from "~/shared/site";

useHead({
  title: "Terms | ServerSnag",
  meta: [{ name: "description", content: "The terms for using ServerSnag: what an alert means, fair use of the site, API and MCP server, and the limits of our liability." }],
});

const { legal } = site;
// The first version: it reaches alerts set up before it 30 days later, as
// "Changes to these terms" promises for every later version.
const updated = "7 December 2026";
const existingFrom = "6 January 2027";
</script>

<template>
  <article class="page-container page-container--sm prose">
    <h1>Terms</h1>
    <p class="muted">
      ServerSnag is free and needs no account. These terms cover the service we run: this site, its API and its MCP server. By using
      any of them you agree to these terms. If you don't agree, don't use the service.
    </p>
    <p class="muted">
      Last updated: {{ updated }}. For alerts set up before that day, these terms apply from {{ existingFrom }}: keeping an alert
      after that day counts as accepting them.
    </p>

    <h2>What we provide</h2>
    <ul>
      <li>
        A live board of the server types a cloud provider reports as orderable, an API and an MCP server with the same data, and
        alerts when a server type you watch is reported orderable again.
      </li>
      <li>It is free. To keep it running, secure and lawful, we may change it, limit it, pause it or stop it at any time.</li>
      <li>You can stop your alerts at any time from your manage link or any unsubscribe link.</li>
      <li>
        The code is published under the <a :href="`${site.sourceUrl}/blob/main/LICENSE`">GNU AGPL, version 3</a>. That licence covers
        the code. These terms cover the service we run with it. An instance someone else runs is theirs, not ours.
      </li>
    </ul>

    <h2>What an alert means</h2>
    <ul>
      <li>
        <strong>An indicator, not a guarantee.</strong> The board, the API, the MCP server and every alert repeat what the provider
        reports. That report can be ahead of or behind what an order accepts. An alert means "worth trying now".
      </li>
      <li>Prices, stock and delivery times come from the provider and can be wrong or out of date. Check them on the provider's site before you order.</li>
      <li>Alerts can arrive late, be grouped or limited, or not arrive at all. Don't rely on ServerSnag where a late or missed alert would cost you.</li>
      <li>Your order is between you and the provider, under the provider's terms. We don't order, reserve or resell servers.</li>
    </ul>

    <h2>Not affiliated with any provider</h2>
    <p>
      ServerSnag is an independent project. It is not affiliated with, endorsed by or sponsored by Hetzner Online GmbH, OVHcloud or
      any other provider it tracks. Their names and trademarks belong to them.
    </p>

    <h2>Your part</h2>
    <ul>
      <li>You are at least 16 years old.</li>
      <li>Send alerts only to a destination that is yours, or that you are allowed to use: your email address, your chat, your webhook.</li>
      <li>
        Keep your manage link and signing secret to yourself. Anyone who has the link can change or stop your alerts, and we cannot
        look it up or restore it for you.
      </li>
      <li>Stay within the rate limits of the API and the MCP server. Don't work around them, or around the check the alert form runs in your browser.</li>
      <li>Don't use ServerSnag to send anyone unwanted messages, to overload or attack any system, or to break the law.</li>
      <li>If an AI app or another tool prepares an alert for you, you decide whether to turn it on. What you turn on is yours.</li>
    </ul>
    <p>We may remove alerts and block addresses that break these rules or put the service at risk.</p>

    <h2>Using the data</h2>
    <p>
      You may use what the API and the MCP server return in your own tools and scripts. It comes with the same limits as everything
      else here: no promise that it is right, current or available.
    </p>

    <h2>No warranty, limited liability</h2>
    <ul>
      <li>As far as the law allows, ServerSnag is provided as it is and as available, without warranties of any kind.</li>
      <li>
        As far as the law allows, we are not liable for a server you did not get, an order that failed, a price that differed, an
        alert that was late, wrong or missing, or for lost profit or other indirect loss.
      </li>
      <li>Our total liability for all claims about ServerSnag is limited to 100 euros.</li>
      <li>
        Nothing here limits liability for damage caused intentionally or through gross negligence, for death or damage to health,
        or any other liability the law does not allow us to limit. If you are a consumer, you keep every right the law of your
        country gives you.
      </li>
    </ul>

    <h2>Privacy</h2>
    <p>The <RouterLink to="/privacy/">privacy page</RouterLink> says what we store, why, and for how long.</p>

    <h2>Law and disputes</h2>
    <p>
      Estonian law governs these terms, and disputes go to Harju County Court in Tallinn, Estonia. If you are a consumer in the
      European Union, you keep the protection of the mandatory consumer law of your country and may sue in its courts. Write to us
      first: most problems can be settled by email.
    </p>

    <h2>Changes to these terms</h2>
    <p>
      We may change these terms when the service or the law changes, or to make them clearer. The new version is posted here with
      its date. It applies at once to alerts you set up after that date, and 30 days later to alerts you already had. Keeping
      an alert after those 30 days counts as accepting the new version. If you don't agree, stop your alerts from your manage link
      before then.
    </p>

    <h2>Who we are</h2>
    <p>
      ServerSnag is run by {{ legal.name }} (registry code {{ legal.registryCode }}), {{ legal.addressLine }}. Write to
      <a :href="`mailto:${legal.privacyEmail}`">{{ legal.privacyEmail }}</a>.
    </p>
  </article>
</template>
