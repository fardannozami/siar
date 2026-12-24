<script setup lang="ts">
import MediaThumb from './MediaThumb.vue'
import PlatformBadge from './PlatformBadge.vue'
import StatusTag from './StatusTag.vue'
import { postStatus, time, type Post } from '../api'
defineProps<{ post: Post }>()
</script>

<template>
  <RouterLink :to="`/posts/${post.id}`" class="post">
    <time class="num" :datetime="post.scheduled_at">{{ time(post.scheduled_at) }}</time>
    <span class="body">
      <span class="text">{{ post.content || post.media[0]?.filename || 'Tanpa teks' }}</span>
      <span class="meta"><PlatformBadge v-for="t in post.targets" :id="t.provider" :key="t.id" /><StatusTag v-if="postStatus(post) !== 'scheduled'" :status="postStatus(post)" /></span>
    </span>
    <span v-if="post.media[0]" class="thumb"><MediaThumb :media="post.media[0]" /><span v-if="post.media.length > 1" class="more num">{{ post.media.length }}</span></span>
  </RouterLink>
</template>

<style scoped>
.post { display: flex; align-items: flex-start; gap: 12px; padding: 14px 16px; text-decoration: none; transition: background-color .15s var(--ease); }
time { flex: none; width: 5ch; color: var(--ink-11); }
.body { flex: 1; display: grid; gap: 8px; min-width: 0; }
.text { overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; }
.meta { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
.meta .tag { margin-left: 4px; }
.meta .tag:first-child { margin-left: 0; }
.thumb { position: relative; flex: none; width: 52px; height: 52px; border-radius: var(--r); box-shadow: 0 0 0 .5px var(--line); overflow: hidden; }
.more { position: absolute; right: 4px; bottom: 4px; min-width: 18px; padding: 0 5px; border-radius: 99px; background: rgb(0 0 0 / .6); color: #fff; font-size: 11px; line-height: 18px; text-align: center; }
.post:active { background: var(--hover); }
.post:focus-visible { outline-offset: -2px; }
@media (hover: hover) and (pointer: fine) { .post:hover { background: var(--hover); } }
@media (min-width: 768px) { .body { grid-template-columns: minmax(0, 1fr) auto; } .post:not(:has(.thumb)) { align-items: center; } }
</style>
