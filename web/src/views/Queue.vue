<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import PostRow from '../components/PostRow.vue'
import Segmented from '../components/Segmented.vue'
import Skeleton from '../components/Skeleton.vue'
import { dayKey, longDay, message, postStatus, recentPosts, type Post, type Status } from '../api'

const tabs: { id: string; label: string; match: Status[]; empty: string }[] = [
  { id: 'next', label: 'Berikutnya', match: ['scheduled', 'publishing'], empty: 'Belum ada post terjadwal' },
  { id: 'attention', label: 'Masalah', match: ['failed', 'uncertain'], empty: 'Tidak ada post bermasalah' },
  { id: 'draft', label: 'Draf', match: ['draft'], empty: 'Belum ada draf' },
  { id: 'done', label: 'Terbit', match: ['published'], empty: 'Belum ada post yang terbit' },
]
const asked = useRoute().query.tab
const tab = ref(tabs.some((t) => t.id === asked) ? (asked as string) : 'next')
const posts = ref<Post[]>([])
const error = ref('')
const loading = ref(true)
const inTab = (id: string) => posts.value.filter((p) => tabs.find((t) => t.id === id)!.match.includes(postStatus(p)))
const shown = computed(() => (tab.value === 'next' ? inTab('next') : inTab(tab.value).toReversed()))
const options = computed(() => tabs.map((t) => ({ id: t.id, label: t.label, count: t.id === 'attention' ? inTab(t.id).length : undefined })))
const groups = computed(() => [...Map.groupBy(shown.value, (p) => dayKey(new Date(p.scheduled_at))).values()])
const dayName = (p: Post) => longDay(new Date(p.scheduled_at))

async function load() {
  try { posts.value = await recentPosts(); error.value = '' }
  catch (e) { error.value = message(e) } finally { loading.value = false }
}
let timer = 0
onMounted(() => { load(); timer = window.setInterval(load, 10000) })
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <div class="col page">
    <header class="head"><h1>Antrean</h1><Segmented v-model="tab" class="seg" :options="options" label="Saring antrean" /></header>
    <Failed v-if="error && !posts.length" :text="error" @retry="load" />
    <Skeleton v-else-if="loading" />
    <div v-else-if="!shown.length" class="empty"><Icon name="queue" :size="24" /><strong>{{ tabs.find((t) => t.id === tab)!.empty }}</strong></div>
    <section v-for="g in groups" v-else :key="g[0]!.id">
      <h2>{{ dayName(g[0]!) }}</h2>
      <div class="card rows"><PostRow v-for="p in g" :key="p.id" :post="p" /></div>
    </section>
  </div>
</template>

<style scoped>
.col { max-width: 800px; margin: 0 auto; }
section + section { margin-top: 24px; }
h2 { margin-bottom: 8px; color: var(--ink-11); font-size: inherit; line-height: inherit; }
@media (max-width: 767px) { .head { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; margin-bottom: 20px; } }
</style>
