<script setup lang="ts">
import { statusLabel, type Status } from '../api'
defineProps<{ status: Status }>()
</script>

<template><span class="tag" :class="status">{{ statusLabel[status] }}</span></template>

<style scoped>
.tag { display: inline-flex; align-items: center; gap: 0.35rem; font-size: 0.82rem; font-weight: 600; white-space: nowrap; color: var(--muted); }
.tag::before { content: ''; width: 8px; height: 8px; border-radius: 50%; background: currentColor; }
.scheduled { color: var(--brand); }
.publishing, .uncertain { color: var(--warn); }
.published { color: var(--good); }
.failed { color: var(--bad); }
.draft::before { background: none; border: 1.5px solid currentColor; }
</style>
