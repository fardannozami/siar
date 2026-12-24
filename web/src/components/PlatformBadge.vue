<script setup lang="ts">
import type { ProviderID } from '../api'
defineProps<{ id: ProviderID }>()
const marks: Record<ProviderID, [string, string, string]> = {
  instagram: ['IG', '#b3246b', 'Instagram'], threads: ['@', '#2a2a2a', 'Threads'], youtube: ['YT', '#b81414', 'YouTube'],
  tiktok: ['TT', '#0b6670', 'TikTok'], linkedin: ['in', '#0a5ba8', 'LinkedIn'], demo: ['D', '#5b6660', 'Demo'],
}
</script>

<template>
  <span class="badge" role="img" :aria-label="marks[id][2]" :title="marks[id][2]" :style="{ background: marks[id][1] }">{{ marks[id][0] }}</span>
</template>

<style scoped>
.badge { display: inline-grid; place-items: center; flex: none; width: 22px; height: 22px; border-radius: 5px; color: #fff; font-size: 11px; font-weight: 700; line-height: 1; }
</style>
