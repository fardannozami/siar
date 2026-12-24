<script setup lang="ts">
import { ref } from 'vue'
import PlatformBadge from './PlatformBadge.vue'
import type { Channel } from '../api'
defineProps<{ channel: Channel }>()
const broken = ref(false) // tautan foto dari platform bisa kedaluwarsa
</script>

<template>
  <span class="avatar">
    <img v-if="channel.avatar_url && !broken" :src="channel.avatar_url" alt="" referrerpolicy="no-referrer" @error="broken = true" />
    <span v-else class="letter" aria-hidden="true">{{ channel.name.trim().charAt(0).toUpperCase() }}</span>
    <PlatformBadge :id="channel.provider" class="mark" />
  </span>
</template>

<style scoped>
.avatar { position: relative; flex: none; width: 36px; height: 36px; }
img, .letter { display: grid; place-items: center; width: 36px; height: 36px; border-radius: 99px; background: var(--ink-4); color: var(--ink-11); object-fit: cover; }
.mark { position: absolute; right: -4px; bottom: -3px; width: 18px; height: 18px; border: 2px solid var(--under, var(--card)); border-radius: 6px; box-shadow: none; }
</style>
