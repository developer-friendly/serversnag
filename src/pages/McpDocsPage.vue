<script setup lang="ts">
import { useHead } from "@unhead/vue";
import { site } from "~/shared/site";
import LinkBox from "../components/LinkBox.vue";
import { MAX_WATCHES } from "../lib/alertSetup";
import { MCP_MAX_CELLS, mcpTools } from "../lib/mcpDocs";

useHead({
  title: "Connect an AI assistant (MCP) | ServerSnag",
  meta: [
    {
      name: "description",
      content:
        "Connect an AI assistant to ServerSnag's MCP server: the address, setup steps, what it can read and how an alert is confirmed.",
    },
  ],
});

const claudeCodeCommand = `claude mcp add --transport http serversnag ${site.mcpUrl}`;
const cursorConfig = JSON.stringify({ mcpServers: { serversnag: { url: site.mcpUrl } } }, null, 2);
const codexConfig = `[mcp_servers.serversnag]
url = "${site.mcpUrl}"`;
</script>

<template>
  <article class="page-container page-container--sm prose">
    <h1>Connect an AI assistant</h1>
    <p class="muted">
      ServerSnag has an MCP server. Add it to your assistant, then ask which servers can be ordered right now, or have it
      prepare an alert for you. No key, no account.
    </p>

    <LinkBox :url="site.mcpUrl" label="Copy address" :open="false" />

    <h2>Add it to your assistant</h2>
    <p>Every assistant needs the address above and nothing else.</p>
    <h3>Claude</h3>
    <p>
      Open Customize &gt; Connectors, click "+ Add" then "Add custom connector", paste the address,
      click "Continue", set Sign-in method to "No sign-in" and click "Add".
    </p>
    <p>
      On a Team or Enterprise plan, an Owner or Primary Owner opens Organization settings &gt; Connectors, clicks "Add",
      hovers over "Custom", selects "Web" and then follows the same steps. Members then open Customize &gt; Connectors
      and click "Connect".
    </p>
    <h3>Claude Code</h3>
    <p>Run this in a terminal:</p>
    <pre><code>{{ claudeCodeCommand }}</code></pre>
    <h3>Cursor</h3>
    <p>
      Add the server to <code>~/.cursor/mcp.json</code> to have it in every project, or to
      <code>.cursor/mcp.json</code> inside one project:
    </p>
    <pre><code>{{ cursorConfig }}</code></pre>
    <p>Save the file. You are connected when Cursor lists the server's tools.</p>
    <h3>Codex</h3>
    <p>Add this to <code>~/.codex/config.toml</code>:</p>
    <pre><code>{{ codexConfig }}</code></pre>
    <h3>ChatGPT</h3>
    <p>
      On the web, go to ChatGPT Plugins, select the plus button, then "Add custom MCP server". Enter a name, paste the
      address under Server URL, and choose "No authentication". Review the risk warning, select "I understand and want
      to continue", then "Create as a plugin", and install the plugin before using it in a conversation. Your
      workspace's permissions can restrict this.
    </p>
    <h3>Another assistant</h3>
    <p>Any assistant that can add a remote MCP server over Streamable HTTP works the same way.</p>

    <h2>What it can do</h2>
    <div class="table-scroll" role="region" aria-label="What the MCP server can do" tabindex="0">
      <table>
        <thead>
          <tr><th scope="col">Tool</th><th scope="col">What it answers</th></tr>
        </thead>
        <tbody>
          <tr v-for="tool in mcpTools" :key="tool.name">
            <th scope="row">{{ tool.name }}</th>
            <td>{{ tool.answers }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <h2>You confirm every alert</h2>
    <p>
      An assistant cannot turn an alert on. It prepares one and gives you a link. The link opens this site with the alert
      form filled in: you check where alerts will go and press "Turn on alerts". The link to change or stop your alerts
      comes to you, never to the assistant.
    </p>
    <p>Prefer ntfy, email or Telegram. A webhook, Discord or Slack address is a secret, and it would pass through your chat history.</p>

    <h2>Things to ask</h2>
    <ul>
      <li>"Which Hetzner Arm servers can I order in Falkenstein right now?"</li>
      <li>"How often did CAX21 come back in the last 30 days?"</li>
      <li>"Is a Kimsufi KS-1 in stock anywhere?"</li>
      <li>"Alert me on ntfy when CCX33 is back in Nuremberg."</li>
      <li>"Email me when a Kimsufi KS-1 is back in stock anywhere."</li>
    </ul>

    <h2>Limits</h2>
    <ul>
      <li>One answer holds at most {{ MCP_MAX_CELLS }} server type and location pairs. Your assistant narrows the question when it needs to.</li>
      <li>One alert watches at most {{ MAX_WATCHES }} pairs.</li>
      <li>Requests are limited per address.</li>
      <li>When a provider stops answering, your assistant is told that availability is unknown, and when it was last checked.</li>
    </ul>
    <p>
      What your assistant reads is what each provider reports: an indicator, not a guarantee.
      <template v-if="site.legalPages">
        See the <RouterLink to="/terms/">Terms</RouterLink> and the <RouterLink to="/privacy/">Privacy</RouterLink> page.
      </template>
    </p>
  </article>
</template>
