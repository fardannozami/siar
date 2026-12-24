<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import MediaThumb from '../components/MediaThumb.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import StatusTag from '../components/StatusTag.vue'
import { api, dateTime, editable, message, type Post, type Target } from '../api'

const id = useRoute().params.id as string
const router = useRouter()
const post = ref<Post | null>(null)
const error = ref('')
const busy = ref(false)

async function load() {
  try { post.value = await api('GET', `/posts/${id}`) } catch (e) { error.value = message(e) }
}
let timer = 0
onMounted(() => { load(); timer = window.setInterval(load, 5000) })
onUnmounted(() => clearInterval(timer))

async function act(fn: () => Promise<unknown>) {
  busy.value = true
  error.value = ''
  try { await fn(); await load() } catch (e) { error.value = message(e) } finally { busy.value = false }
}
function retry(t: Target) {
  const force = t.status === 'uncertain'
  if (force && !confirm(`Terbitkan ulang ke ${t.channel_name}? Jika post sebelumnya ternyata sudah terbit, hasilnya akan ganda.`)) return
  act(() => api('POST', `/targets/${t.id}/retry`, { force }))
}
async function remove() {
  if (!confirm('Hapus post ini dari Siar? Yang sudah terbit di platform tidak ikut terhapus.')) return
  try { await api('DELETE', `/posts/${id}`); router.push('/') } catch (e) { error.value = message(e) }
}
</script>

<template>
  <p v-if="error" class="notice" role="alert">{{ error }}</p>
  <template v-if="post">
    <header class="head">
      <h1>{{ dateTime(post.scheduled_at) }}</h1>
      <div class="row">
        <RouterLink v-if="editable(post)" class="btn" :to="`/posts/${id}/edit`">Ubah</RouterLink>
        <button class="btn danger" @click="remove">Hapus</button>
      </div>
    </header>
    <div class="cols">
      <section class="stack">
        <p class="content">{{ post.content || 'Tanpa teks' }}</p>
        <div class="media"><MediaThumb v-for="m in post.media" :key="m.id" :media="m" controls /></div>
      </section>
      <section class="panel stack">
        <h2>Status per kanal</h2>
        <p v-if="!post.targets.length" class="muted">Belum ada kanal yang dipilih.</p>
        <div v-for="t in post.targets" :key="t.id" class="target">
          <div class="row"><PlatformBadge :id="t.provider" /><strong>{{ t.channel_name }}</strong><StatusTag :status="t.status" /></div>
          <p v-if="t.error" class="small" :class="t.status === 'publishing' ? 'muted' : 'error'">{{ t.error }}<template v-if="t.status === 'publishing'"> Akan dicoba lagi otomatis.</template></p>
          <p v-if="t.content !== null" class="small muted">Teks khusus: {{ t.content }}</p>
          <div class="row">
            <a v-if="t.url" class="btn" :href="t.url" target="_blank" rel="noopener">Lihat post</a>
            <button v-if="t.status === 'uncertain'" class="btn" :disabled="busy" @click="act(() => api('POST', `/targets/${t.id}/confirm`))">Sudah terbit</button>
            <button v-if="t.status === 'failed' || t.status === 'uncertain'" class="btn" :disabled="busy" @click="retry(t)">Terbitkan ulang</button>
          </div>
        </div>
      </section>
    </div>
  </template>
  <p v-else-if="!error" class="muted">Memuat…</p>
</template>

<style scoped>
.notice { margin-bottom: 1rem; }
.cols { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 1.6rem; align-items: start; }
.content { white-space: pre-wrap; overflow-wrap: anywhere; font-size: 1.05rem; max-width: 60ch; }
.media { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 0.6rem; }
.target { display: grid; gap: 0.5rem; padding-top: 0.9rem; border-top: 1px solid var(--line); overflow-wrap: anywhere; }
@media (max-width: 900px) { .cols { grid-template-columns: minmax(0, 1fr); } }
</style>
