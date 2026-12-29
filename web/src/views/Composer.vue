<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Avatar from '../components/Avatar.vue'
import Icon from '../components/Icon.vue'
import MediaThumb from '../components/MediaThumb.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import Skeleton from '../components/Skeleton.vue'
import TargetSettings from '../components/TargetSettings.vue'
import WhenPicker from '../components/WhenPicker.vue'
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
const busy = ref<'' | 'draft' | 'schedule' | 'now'>('')
const ready = ref(false)

const defaults: Record<ProviderID, Settings> = {
  instagram: { type: 'post' }, threads: {}, youtube: { privacy: 'public' }, linkedin: { visibility: 'PUBLIC' }, tiktok: {}, demo: {},
}
const limits: Partial<Record<ProviderID, number>> = { instagram: 2200, threads: 500, youtube: 5000, tiktok: 2200, linkedin: 3000 }
const selected = computed(() => channels.value.filter((c) => choices[c.id]?.on))
const hasVideo = computed(() => media.value.some(isVideo))
const seconds = computed(() => Math.max(0, ...media.value.filter(isVideo).map((m) => m.duration_ms / 1000)))
const blocks = reactive<Record<string, string>>({})
const blocked = computed(() => { const c = selected.value.find((c) => blocks[c.id]); return c && { name: c.name, reason: blocks[c.id]! } })
// Batas huruf terketat di antara kanal yang memakai teks bersama.
const tightest = computed(() => selected.value.filter((c) => !choices[c.id]!.custom && limits[c.provider]).sort((a, b) => limits[a.provider]! - limits[b.provider]!)[0])
// Platform ini punya isian wajib, jadi pengaturannya langsung terbuka.
const needsInput = (c: Channel) => c.provider === 'youtube' || c.provider === 'tiktok'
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
  busy.value = mode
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
  } finally { busy.value = '' }
}

// Di HP tombol simpan menempel di bawah, jadi pesan galat bisa berada di luar layar.
const notice = ref<HTMLElement>()
watch(error, async (e) => { if (e) { await nextTick(); notice.value?.scrollIntoView({ block: 'center' }) } })
const whenLabel = computed(() => {
  const d = new Date(at.value)
  return isNaN(d.getTime()) ? '' : d.toLocaleString('id-ID', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
})
</script>

<template>
  <div class="col page">
  <header class="head"><h1>{{ id ? 'Ubah post' : 'Tulis post' }}</h1></header>
  <Skeleton v-if="!ready && !error" />
  <div v-if="ready" class="cols">
    <section class="stack">
      <fieldset>
        <legend>Terbit di</legend>
        <div v-if="!channels.length" class="empty"><strong>Belum ada akun terhubung</strong><span><RouterLink to="/channels">Hubungkan akun</RouterLink> dulu, atau simpan sebagai draf.</span></div>
        <div v-else class="tiles">
          <label v-for="c in channels" :key="c.id" class="tile">
            <Avatar :channel="c" />
            <span class="name">{{ c.name }}<span v-if="c.status !== 'active'" class="error small"><br />Perlu dihubungkan ulang</span><span v-else-if="c.username" class="muted small"><br />@{{ c.username }}</span></span>
            <input v-model="choices[c.id]!.on" type="checkbox" />
          </label>
        </div>
      </fieldset>

      <label class="field">Teks<textarea v-model="content" class="input" rows="6" placeholder="Tulis caption untuk semua kanal" />
        <span v-if="tightest" class="small num" :class="length(tightest) > limits[tightest.provider]! ? 'error' : 'muted'">{{ length(tightest) }} / {{ limits[tightest.provider] }} huruf{{ selected.length > 1 ? `, batas ${tightest.name}` : '' }}</span></label>

      <div class="drop" @dragover.prevent @drop.prevent="addFiles($event.dataTransfer?.files)">
        <ul class="thumbs">
          <li v-for="(m, i) in media" :key="m.id">
            <MediaThumb :media="m" />
            <div class="tools">
              <button v-if="i > 0" type="button" aria-label="Geser ke kiri" @click="move(i, -1)"><Icon name="prev" /></button>
              <button v-if="i < media.length - 1" type="button" aria-label="Geser ke kanan" @click="move(i, 1)"><Icon name="next" /></button>
              <button type="button" :aria-label="`Lepas ${m.filename}`" @click="media.splice(i, 1)"><Icon name="close" /></button>
            </div>
          </li>
          <li class="add" :class="{ wide: !media.length }"><label class="pick"><Icon name="image" :size="20" />{{ media.length ? 'Tambah' : 'Tambah foto atau video' }}<input type="file" multiple accept="image/jpeg,image/png,image/webp,video/mp4,video/quicktime" @change="pick" /></label></li>
        </ul>
        <p v-for="u in uploads" :key="u.name" class="small muted num" role="status">Mengunggah {{ u.name }}: {{ u.pct }}%</p>
      </div>

      <section v-if="selected.length">
        <p class="label">Pengaturan per kanal</p>
        <div class="card rows">
          <details v-for="c in selected" :key="c.id" :open="needsInput(c)">
            <summary><PlatformBadge :id="c.provider" /><span class="name">{{ c.name }}</span><span v-if="choices[c.id]!.custom" class="muted small">Teks khusus</span><Icon name="down" class="chev" /></summary>
            <div class="settings">
              <label class="toggle">Pakai teks khusus<input v-model="choices[c.id]!.custom" class="switch" type="checkbox" role="switch" @change="choices[c.id]!.content ||= content" /></label>
              <label v-if="choices[c.id]!.custom" class="field"><textarea v-model="choices[c.id]!.content" class="input" rows="4" :aria-label="`Teks khusus ${c.name}`" />
                <span v-if="limits[c.provider]" class="small num" :class="length(c) > limits[c.provider]! ? 'error' : 'muted'">{{ length(c) }} / {{ limits[c.provider] }} huruf</span></label>
              <TargetSettings v-model="choices[c.id]!.settings" :channel="c" :has-video="hasVideo" :seconds="seconds" @blocked="blocks[c.id] = $event" />
            </div>
          </details>
        </div>
      </section>
    </section>

    <aside class="side">
      <WhenPicker v-model="at" />
      <div v-if="error" ref="notice" class="notice" role="alert">{{ error }}
        <ul v-if="issues.length"><li v-for="(i, n) in issues" :key="n"><strong v-if="i.channel">{{ i.channel }}: </strong>{{ i.message }}</li></ul>
      </div>
      <p v-if="blocked" class="small muted" role="status">{{ blocked.name }}: {{ blocked.reason }}</p>
      <div class="go" :title="blocked?.reason"><button class="btn primary num" :disabled="!!busy || uploads.length > 0 || !!blocked" @click="save('schedule')">{{ busy === 'schedule' ? 'Menjadwalkan…' : `Jadwalkan ${whenLabel}` }}</button></div>
      <div class="now" :title="blocked?.reason"><button class="btn" :disabled="!!busy || uploads.length > 0 || !!blocked" @click="save('now')">{{ busy === 'now' ? 'Menerbitkan…' : 'Terbitkan sekarang' }}</button></div>
      <button class="btn" :disabled="!!busy || uploads.length > 0" @click="save('draft')">{{ busy === 'draft' ? 'Menyimpan…' : 'Simpan draf' }}</button>
    </aside>
  </div>
  <p v-else-if="error" class="notice" role="alert">{{ error }}</p>
  </div>
</template>

<style scoped>
.col { max-width: 960px; margin: 0 auto; }
.cols { display: grid; grid-template-columns: minmax(0, 1fr) 272px; gap: 40px; align-items: start; }
.side { position: sticky; top: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.side fieldset { margin-bottom: 8px; }
:is(.go, .now) .btn { width: 100%; }
legend { padding: 0 0 8px; }
.tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 10px; }
.tile { --under: var(--ink-2); display: flex; align-items: center; gap: 10px; min-height: 44px; padding: 10px 12px; border-radius: var(--r); background: var(--ink-2); cursor: pointer; transition: background-color .15s var(--ease), scale .15s var(--ease); }
.tile:has(:checked) { --under: var(--ink-3); background: var(--ink-3); }
.tile:active { scale: .99; }
.tile:has(:focus-visible) { outline: 2px solid var(--ink-10); outline-offset: 2px; }
.tile input { margin: 0; outline: 0; }
.name { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.drop { display: grid; gap: 12px; }
.thumbs { display: grid; grid-template-columns: repeat(auto-fill, minmax(104px, 1fr)); gap: 10px; }
.thumbs li { position: relative; aspect-ratio: 1; border-radius: var(--r-card); box-shadow: 0 0 0 .5px var(--line); overflow: hidden; }
.thumbs .add { box-shadow: none; overflow: visible; }
.thumbs .wide { grid-column: 1 / -1; aspect-ratio: auto; height: 72px; }
.pick { position: relative; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px; width: 100%; height: 100%; border-radius: var(--r-card); background: var(--control); box-shadow: var(--shadow-button); cursor: pointer; transition: scale .15s var(--ease), background-color .15s var(--ease); }
.pick svg { color: var(--ink-10); }
.wide .pick { flex-direction: row; gap: 8px; }
.pick:active { scale: .98; background: var(--control-hover); }
.pick input { position: absolute; inset: 0; opacity: 0; cursor: pointer; }
.pick:focus-within { outline: 2px solid var(--ink-10); outline-offset: 2px; }
.tools { position: absolute; inset: auto 4px 4px; display: flex; justify-content: flex-end; }
.tools button { display: grid; place-items: center; width: 32px; height: 36px; padding: 0; border: 0; background: rgb(0 0 0 / .6); color: #fff; cursor: pointer; }
.tools button:first-child { border-radius: 99px 0 0 99px; }
.tools button:last-child { border-radius: 0 99px 99px 0; }
.tools button:only-child { width: 36px; border-radius: 99px; }
.label { margin-bottom: 8px; }
summary { display: flex; align-items: center; gap: 12px; min-height: 48px; padding: 0 16px; border-radius: inherit; list-style: none; cursor: pointer; }
summary::-webkit-details-marker { display: none; }
summary:focus-visible { outline-offset: -2px; }
.chev { color: var(--ink-9); transition: rotate .15s var(--ease); }
[open] > summary .chev { rotate: 180deg; }
.settings { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; padding: 4px 16px 20px; }
:where([data-theme='dark']) .tile:has(:checked) { background: var(--ink-4); }
@media (max-width: 1000px) { .cols { grid-template-columns: minmax(0, 1fr); gap: 20px; } .side { position: static; } }
@media (max-width: 767px) {
  .head { margin-bottom: 16px; }
  .tiles { grid-template-columns: minmax(0, 1fr); gap: 8px; }
  .thumbs { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .cols { padding-bottom: 24px; }
  .go { position: fixed; z-index: 4; inset: auto 0 0; padding: 12px var(--gutter) max(16px, env(safe-area-inset-bottom)); background: var(--surface); box-shadow: 0 -.5px 0 var(--line); }
}
</style>
