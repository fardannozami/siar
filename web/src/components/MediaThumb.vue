<script setup lang="ts">
import { isVideo, mediaURL, type Media } from '../api'
defineProps<{ media: Media; controls?: boolean }>()
</script>

<template>
  <video v-if="isVideo(media)" :src="mediaURL(media)" :controls="controls" preload="metadata" muted playsinline />
  <img v-else :src="mediaURL(media)" :alt="media.filename" loading="lazy" />
</template>

<style scoped>
img, video { display: block; width: 100%; height: 100%; object-fit: cover; background: var(--ink-3); }
</style>
