<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import MediaThumb from '../components/MediaThumb.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import Skeleton from '../components/Skeleton.vue'
import StatusTag from '../components/StatusTag.vue'
import { api, dateTime, editable, message, type Post, type Target } from '../api'
import { ask } from '../confirm'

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
async function retry(t: Target) {
  const force = t.status === 'uncertain'
  if (force && !(await ask({ title: `Terbitkan ulang ke ${t.channel_name}?`, text: 'Jika post sebelumnya ternyata sudah terbit, hasilnya akan ganda.', action: 'Terbitkan ulang' }))) return
  act(() => api('POST', `/targets/${t.id}/retry`, { force }))
}
async function remove() {
  if (!(await ask({ title: 'Hapus post ini?', text: 'Post dihapus dari Siar saja. Yang sudah terbit di platform tidak ikut terhapus.', action: 'Hapus', danger: true }))) return
  try { await api('DELETE', `/posts/${id}`); router.push('/') } catch (e) { error.value = message(e) }
}
</script>

<template>
  <div class="col page">
    <p v-if="error" class="notice" role="alert">{{ error }}</p>
    <template v-if="post">
      <header class="head">
        <h1>{{ dateTime(post.scheduled_at) }}</h1>
        <div class="row actions">
          <button class="btn danger" @click="remove">Hapus</button>
          <RouterLink v-if="editable(post)" class="btn" :to="`/posts/${id}/edit`">Ubah post</RouterLink>
        </div>
      </header>
      <p class="content">{{ post.content || 'Tanpa teks' }}</p>
      <div v-if="post.media.length" class="media"><MediaThumb v-for="m in post.media" :key="m.id" :media="m" controls /></div>
      <p v-if="post.media.some((m) => m.archived)" class="muted small">Video dihapus dari server 7 hari setelah terbit. Yang tampil di sini gambar pratinjaunya.</p>
      <h2>Status per kanal</h2>
      <div v-if="!post.targets.length" class="empty"><strong>Belum ada kanal dipilih</strong><span>Ubah post untuk memilih kanal.</span></div>
      <div v-else class="card rows">
        <div v-for="t in post.targets" :key="t.id" class="target">
          <div class="line"><PlatformBadge :id="t.provider" /><span class="name">{{ t.channel_name }}</span><StatusTag :status="t.status" /></div>
          <p v-if="t.error" class="small" :class="t.status === 'publishing' ? 'muted' : 'error'">{{ t.error }}<template v-if="t.status === 'publishing'"> Akan dicoba lagi otomatis.</template></p>
          <p v-if="t.content !== null" class="small muted">Teks khusus: {{ t.content }}</p>
          <div v-if="t.url || t.status === 'failed' || t.status === 'uncertain'" class="row">
            <a v-if="t.url" class="btn pill" :href="t.url" target="_blank" rel="noopener">Lihat post</a>
            <button v-if="t.status === 'uncertain'" class="btn pill" :disabled="busy" @click="act(() => api('POST', `/targets/${t.id}/confirm`))">Sudah terbit</button>
            <button v-if="t.status === 'failed' || t.status === 'uncertain'" class="btn pill" :disabled="busy" @click="retry(t)">Terbitkan ulang</button>
          </div>
        </div>
      </div>
    </template>
    <Skeleton v-else-if="!error" :rows="3" />
  </div>
</template>

<style scoped>
.col { max-width: 800px; margin: 0 auto; }
.notice { margin-bottom: 20px; }
.content { max-width: 70ch; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 16px; line-height: 24px; }
.media { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 12px; margin-top: 20px; }
.media > * { border-radius: var(--r-card); box-shadow: 0 0 0 .5px var(--line); }
h2 { margin: 32px 0 12px; }
.target { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; padding: 16px; overflow-wrap: anywhere; }
.line { display: flex; align-items: center; gap: 12px; }
.name { flex: 1; min-width: 0; }
@media (max-width: 767px) { .head { display: grid; grid-template-columns: minmax(0, 1fr); } .actions { flex-wrap: nowrap; } .actions .btn { flex: 1; } }
</style>
