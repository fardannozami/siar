<script setup lang="ts">
import PlatformBadge from './PlatformBadge.vue'
import StatusTag from './StatusTag.vue'
import { postStatus, time, type Post } from '../api'
defineProps<{ post: Post }>()
</script>

<template>
  <RouterLink :to="`/posts/${post.id}`" class="post">
    <time class="num" :datetime="post.scheduled_at">{{ time(post.scheduled_at) }}</time>
    <span class="text">{{ post.content || post.media[0]?.filename || 'Tanpa teks' }}</span>
    <span v-if="postStatus(post) !== 'scheduled'" class="tag"><StatusTag :status="postStatus(post)" /></span>
    <span class="logos"><PlatformBadge v-for="t in post.targets" :id="t.provider" :key="t.id" /></span>
  </RouterLink>
</template>

<style scoped>
.post { display: flex; align-items: center; gap: 12px; min-height: 48px; padding: 12px 16px; text-decoration: none; transition: background-color .15s var(--ease); }
time { flex: none; width: 5ch; color: var(--ink-11); }
.text { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.logos { display: flex; gap: 4px; }
.post:active { background: var(--hover); }
.post:focus-visible { outline-offset: -2px; }
@media (hover: hover) and (pointer: fine) { .post:hover { background: var(--hover); } }
@media (max-width: 767px) {
  .post { display: grid; grid-template-columns: 5ch minmax(0, 1fr) auto; gap: 8px 12px; align-items: start; }
  .text { white-space: normal; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; }
  .logos { grid-area: 1 / 3; padding-top: 2px; }
  .tag { grid-area: 2 / 2; }
}
</style>
