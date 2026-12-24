<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import MediaThumb from '../components/MediaThumb.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import TargetSettings from '../components/TargetSettings.vue'
import { api, ApiError, isVideo, message, toLocalInput, upload, type Channel, type Issue, type Media, type Post, type ProviderID, type Settings } from '../api'

interface Choice { on: boolean; custom: boolean; content: string; settings: Settings }

const route = useRoute()
const router = useRouter()
const id = route.params.id as string | undefined
const channels = ref<Channel[]>([])
const choices = reactive<Record<string, Choice>>({})
const content = ref('')
const media = ref<Media[]>([])
const uploads = ref<{ name: string; pct: number }[]>([])
const at = ref(defaultTime())
const error = ref('')
const issues = ref<Issue[]>([])
const busy = ref(false)
const ready = ref(false)

const defaults: Record<ProviderID, Settings> = {
  instagram: { type: 'post' }, threads: {}, youtube: { privacy: 'public' }, linkedin: { visibility: 'PUBLIC' }, tiktok: {}, demo: {},
}
const limits: Partial<Record<ProviderID, number>> = { instagram: 2200, threads: 500, youtube: 5000, tiktok: 2200, linkedin: 3000 }
const selected = computed(() => channels.value.filter((c) => choices[c.id]?.on))
const hasVideo = computed(() => media.value.some(isVideo))
const length = (c: Channel) => [...(choices[c.id]!.custom ? choices[c.id]!.content : content.value)].length

function defaultTime() {
  const d = new Date(Date.now() + 3600e3)
  d.setMinutes(0, 0, 0)
  const q = route.query.date
  if (typeof q === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(q)) {
    const day = new Date(`${q}T09:00`)
    if (day.getTime() > Date.now()) return toLocalInput(day)
  }
  return toLocalInput(d)
}

onMounted(async () => {
  try {
    channels.value = await api<Channel[]>('GET', '/channels')
    for (const c of channels.value) choices[c.id] = { on: false, custom: false, content: '', settings: { ...defaults[c.provider] } }
    if (id) {
      const p = await api<Post>('GET', `/posts/${id}`)
      content.value = p.content
      media.value = p.media
      at.value = toLocalInput(new Date(p.scheduled_at))
      for (const t of p.targets) {
        if (choices[t.channel_id]) choices[t.channel_id] = { on: true, custom: t.content !== null, content: t.content ?? '', settings: t.settings }
      }
    }
    ready.value = true
  } catch (e) { error.value = message(e) }
})

async function addFiles(files: FileList | null | undefined) {
  error.value = ''
  for (const f of files ?? []) {
    uploads.value.push({ name: f.name, pct: 0 })
    const u = uploads.value.at(-1)!
    try { media.value.push(await upload(f, (n) => (u.pct = n))) }
    catch (e) { error.value = `${f.name}: ${message(e)}` }
    finally { uploads.value = uploads.value.filter((x) => x !== u) }
  }
}
function pick(e: Event) {
  const el = e.target as HTMLInputElement
  addFiles(el.files).then(() => (el.value = ''))
}
function move(i: number, by: number) {
  const [m] = media.value.splice(i, 1)
  media.value.splice(i + by, 0, m!)
}

async function save(mode: 'draft' | 'schedule' | 'now') {
  error.value = ''
  issues.value = []
  const when = mode === 'now' ? new Date() : new Date(at.value)
  if (isNaN(when.getTime())) { error.value = 'Isi tanggal dan jam terbit.'; return }
  if (mode === 'schedule' && when.getTime() < Date.now()) { error.value = 'Waktu terbit sudah lewat. Pilih waktu lain atau terbitkan sekarang.'; return }
  const undisclosed = selected.value.find((c) => { const s = choices[c.id]!.settings; return s.commercial && !s.your_brand && !s.branded_content })
  if (mode !== 'draft' && undisclosed) { error.value = `${undisclosed.name}: pilih jenis promosi untuk TikTok.`; return }
  busy.value = true
  try {
    const p = await api<Post>(id ? 'PUT' : 'POST', id ? `/posts/${id}` : '/posts', {
      content: content.value, scheduled_at: when.toISOString(), draft: mode === 'draft', media_ids: media.value.map((m) => m.id),
      targets: selected.value.map((c) => {
        const x = choices[c.id]!
        return { channel_id: c.id, content: x.custom ? x.content : null, settings: x.settings }
      }),
    })
    router.push(`/posts/${p.id}`)
  } catch (e) {
    error.value = message(e)
    if (e instanceof ApiError) issues.value = e.issues
  } finally { busy.value = false }
}
</script>

<template>
  <header class="head"><h1>{{ id ? 'Ubah post' : 'Tulis post' }}</h1></header>
  <p v-if="!ready && !error" class="muted">Memuat…</p>
  <div v-if="ready" class="cols">
    <section class="stack">
      <label class="field">Teks<textarea v-model="content" class="input" rows="9" placeholder="Tulis caption yang dipakai semua kanal…" /></label>

      <div class="drop" @dragover.prevent @drop.prevent="addFiles($event.dataTransfer?.files)">
        <ul v-if="media.length" class="thumbs">
          <li v-for="(m, i) in media" :key="m.id">
            <MediaThumb :media="m" />
            <div class="tools">
              <button v-if="i > 0" aria-label="Geser ke kiri" @click="move(i, -1)">←</button>
              <button v-if="i < media.length - 1" aria-label="Geser ke kanan" @click="move(i, 1)">→</button>
              <button :aria-label="`Lepas ${m.filename}`" @click="media.splice(i, 1)">×</button>
            </div>
          </li>
        </ul>
        <div class="row">
          <label class="btn pick">Tambah foto atau video<input type="file" multiple accept="image/jpeg,image/png,image/webp,video/mp4,video/quicktime" @change="pick" /></label>
          <span class="muted small">atau seret file ke sini</span>
        </div>
        <p v-for="u in uploads" :key="u.name" class="small" role="status">Mengunggah {{ u.name }}: {{ u.pct }}%</p>
      </div>

      <section v-for="c in selected" :key="c.id" class="panel stack">
        <div class="row"><PlatformBadge :id="c.provider" /><h2>{{ c.name }}</h2>
          <span v-if="limits[c.provider]" class="count small" :class="length(c) > limits[c.provider]! ? 'error' : 'muted'">{{ length(c) }} / {{ limits[c.provider] }}</span></div>
        <label class="check"><input v-model="choices[c.id]!.custom" type="checkbox" @change="choices[c.id]!.content ||= content" />Pakai teks khusus untuk kanal ini</label>
        <textarea v-if="choices[c.id]!.custom" v-model="choices[c.id]!.content" class="input" rows="5" :aria-label="`Teks khusus ${c.name}`" />
        <TargetSettings v-model="choices[c.id]!.settings" :channel="c" :has-video="hasVideo" />
      </section>
    </section>

    <aside class="panel stack side-panel">
      <fieldset>
        <legend>Terbit di</legend>
        <p v-if="!channels.length" class="muted">Belum ada kanal. <RouterLink to="/channels">Hubungkan akun</RouterLink> dulu, atau simpan sebagai draf.</p>
        <label v-for="c in channels" :key="c.id" class="check chan">
          <input v-model="choices[c.id]!.on" type="checkbox" /><PlatformBadge :id="c.provider" />
          <span>{{ c.name }}<br v-if="c.status !== 'active'" /><span v-if="c.status !== 'active'" class="error small">Perlu dihubungkan ulang</span></span>
        </label>
      </fieldset>
      <label class="field">Waktu terbit<input v-model="at" class="input" type="datetime-local" /></label>
      <div v-if="error" class="notice" role="alert">{{ error }}
        <ul v-if="issues.length"><li v-for="(i, n) in issues" :key="n"><strong v-if="i.channel">{{ i.channel }}: </strong>{{ i.message }}</li></ul>
      </div>
      <button class="btn primary" :disabled="busy || uploads.length > 0" @click="save('schedule')">Jadwalkan</button>
      <button class="btn" :disabled="busy || uploads.length > 0" @click="save('now')">Terbitkan sekarang</button>
      <button class="btn" :disabled="busy || uploads.length > 0" @click="save('draft')">Simpan draf</button>
    </aside>
  </div>
  <p v-else-if="error" class="notice" role="alert">{{ error }}</p>
</template>

<style scoped>
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 1.6rem; align-items: start; }
.side-panel { position: sticky; top: 1.6rem; }
fieldset { border: 0; margin: 0; padding: 0; display: grid; gap: 0.2rem; }
legend { font-weight: 600; font-size: 0.9rem; padding: 0 0 0.3rem; }
.chan { padding: 0.4rem 0; overflow-wrap: anywhere; }
.count { margin-left: auto; font-variant-numeric: tabular-nums; }
.drop { border: 1px dashed var(--line); border-radius: var(--radius); padding: 0.9rem; display: grid; gap: 0.8rem; }
.pick { position: relative; overflow: hidden; }
.pick input { position: absolute; inset: 0; opacity: 0; cursor: pointer; }
.pick:focus-within { outline: 2px solid var(--signal); outline-offset: 2px; }
.thumbs { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: 0.6rem; }
.thumbs li { position: relative; aspect-ratio: 1; border-radius: 6px; overflow: hidden; }
.tools { position: absolute; inset: auto 0 0; display: flex; justify-content: flex-end; gap: 1px; }
.tools button { width: 34px; height: 34px; border: 0; background: #0e1917d9; color: #fff; cursor: pointer; }
@media (max-width: 900px) { .cols { grid-template-columns: minmax(0, 1fr); } .side-panel { position: static; } }
</style>
