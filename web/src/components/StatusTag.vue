<script setup lang="ts">
import { statusLabel, type Status } from '../api'
defineProps<{ status: Status }>()
</script>

<template><span class="tag" :class="status">{{ statusLabel[status] }}</span></template>

<style scoped>
.tag { display: inline-block; height: var(--badge); padding: 0 8px; border-radius: 99px; background: var(--control); color: var(--ink-11); box-shadow: var(--shadow-button); font-size: var(--badge-text, 12px); line-height: var(--badge); white-space: nowrap; }
.publishing { background: var(--blue-3); color: var(--blue-11); box-shadow: var(--shadow-badge); }
.uncertain { background: var(--amber-3); color: var(--amber-11); box-shadow: var(--shadow-badge); }
.published { background: var(--green-3); color: var(--green-11); box-shadow: var(--shadow-badge); }
.failed { background: var(--red-3); color: var(--red-11); box-shadow: var(--shadow-badge); }
@media (max-width: 767px) { .tag { --badge-text: 14px; } }
</style>
