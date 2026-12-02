<script setup lang="ts">
import { useHead } from "@unhead/vue";

useHead({ title: "Page not found | ServerSnag", meta: [{ name: "robots", content: "noindex" }] });
</script>

<template>
  <div class="page-container page-container--sm page">
    <h1>Page not found</h1>
    <p class="muted">That page doesn't exist. The live board is on the home page.</p>
    <RouterLink to="/" class="btn btn--primary">See what's orderable</RouterLink>
  </div>
</template>

<style scoped>
.page { padding-block: var(--space-10); display: grid; gap: var(--space-4); justify-items: start; }
.page > * { margin: 0; }
</style>
