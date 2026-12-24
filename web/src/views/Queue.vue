<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import StatusTag from '../components/StatusTag.vue'
import { api, dateTime, message, postStatus, type Post, type Status } from '../api'

const tabs: { id: string; label: string; match: Status[]; empty: string }[] = [
  { id: 'next', label: 'Berikutnya', match: ['scheduled', 'publishing'], empty: 'Tidak ada post yang menunggu terbit.' },
  { id: 'attention', label: 'Perlu perhatian', match: ['failed', 'uncertain'], empty: 'Tidak ada post yang gagal.' },
  { id: 'draft', label: 'Draf', match: ['draft'], empty: 'Tidak ada draf.' },
  { id: 'done', label: 'Terbit', match: ['published'], empty: 'Belum ada post yang terbit.' },
]
const tab = ref('next')
const posts = ref<Post[]>([])
const error = ref('')
const loading = ref(true)
const inTab = (id: string) => posts.value.filter((p) => tabs.find((t) => t.id === id)!.match.includes(postStatus(p)))
const shown = computed(() => (tab.value === 'next' ? inTab('next') : inTab(tab.value).toReversed()))

async function load() {
  const day = 864e5
  const from = new Date(Date.now() - 90 * day).toISOString(), to = new Date(Date.now() + 365 * day).toISOString()
  try { posts.value = await api('GET', `/posts?from=${from}&to=${to}`); error.value = '' }
  catch (e) { error.value = message(e) } finally { loading.value = false }
}
let timer = 0
onMounted(() => { load(); timer = window.setInterval(load, 10000) })
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <header class="head"><h1>Antrean</h1></header>
  <div class="row tabs">
    <button v-for="t in tabs" :key="t.id" class="btn" :class="{ primary: tab === t.id }" :aria-pressed="tab === t.id" @click="tab = t.id">{{ t.label }} {{ inTab(t.id).length }}</button>
  </div>
  <p v-if="error" class="notice" role="alert">{{ error }}</p>
  <p v-else-if="loading" class="muted">Memuat…</p>
  <p v-else-if="!shown.length" class="muted">{{ tabs.find((t) => t.id === tab)!.empty }}</p>
  <ul v-else class="list">
    <li v-for="p in shown" :key="p.id">
      <RouterLink :to="`/posts/${p.id}`">
        <span class="row"><strong>{{ dateTime(p.scheduled_at) }}</strong><StatusTag :status="postStatus(p)" /></span>
        <span class="text">{{ p.content || p.media[0]?.filename || 'Tanpa teks' }}</span>
        <span class="row"><PlatformBadge v-for="t in p.targets" :id="t.provider" :key="t.id" /></span>
      </RouterLink>
    </li>
  </ul>
</template>

<style scoped>
.tabs { margin-bottom: 1rem; }
.list { list-style: none; margin: 0; padding: 0; background: var(--panel); border: 1px solid var(--line); border-radius: var(--radius); }
li + li { border-top: 1px solid var(--line); }
li a { display: grid; gap: 0.35rem; padding: 0.9rem 1.1rem; text-decoration: none; }
li a:hover { background: var(--sunk); }
.text { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
