<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import StatusTag from '../components/StatusTag.vue'
import { api, dayKey, editable, message, postStatus, statusLabel, time, type Post } from '../api'

const now = new Date()
const month = ref(new Date(now.getFullYear(), now.getMonth(), 1))
const posts = ref<Post[]>([])
const error = ref('')
const loading = ref(true)
const dragging = ref<Post | null>(null)
const over = ref('')

// Minggu dimulai hari Senin.
const days = computed(() => {
  const y = month.value.getFullYear(), m = month.value.getMonth()
  const lead = (month.value.getDay() + 6) % 7
  const weeks = Math.ceil((lead + new Date(y, m + 1, 0).getDate()) / 7)
  return Array.from({ length: weeks * 7 }, (_, i) => new Date(y, m, 1 - lead + i))
})
const byDay = computed(() => Map.groupBy(posts.value, (p) => dayKey(new Date(p.scheduled_at))))
const title = computed(() => month.value.toLocaleDateString('id-ID', { month: 'long', year: 'numeric' }))
const today = dayKey(now)
const past = (d: Date) => dayKey(d) < today

let seq = 0
async function load() {
  const id = ++seq
  const from = days.value[0]!, last = days.value.at(-1)!
  const to = new Date(last.getFullYear(), last.getMonth(), last.getDate() + 1)
  try {
    const r = await api<Post[]>('GET', `/posts?from=${from.toISOString()}&to=${to.toISOString()}`)
    if (id === seq) { posts.value = r; error.value = '' }
  } catch (e) { if (id === seq) error.value = message(e) } finally { loading.value = false }
}
watch(month, load)
let timer = 0
onMounted(() => { load(); timer = window.setInterval(() => !dragging.value && load(), 15000) })
onUnmounted(() => clearInterval(timer))

const shift = (n: number) => { month.value = new Date(month.value.getFullYear(), month.value.getMonth() + n, 1) }

async function drop(d: Date) {
  const p = dragging.value
  dragging.value = null
  over.value = ''
  if (!p) return
  const at = new Date(p.scheduled_at)
  if (dayKey(at) === dayKey(d)) return
  at.setFullYear(d.getFullYear(), d.getMonth(), d.getDate())
  let failed = ''
  try { await api('POST', `/posts/${p.id}/reschedule`, { scheduled_at: at.toISOString() }) } catch (e) { failed = message(e) }
  await load()
  if (failed) error.value = `Jadwal tidak berubah: ${failed}`
}
</script>

<template>
  <header class="head">
    <h1 class="month">{{ title }}</h1>
    <div class="row">
      <button class="btn" aria-label="Bulan sebelumnya" @click="shift(-1)">←</button>
      <button class="btn" @click="month = new Date(now.getFullYear(), now.getMonth(), 1)">Hari ini</button>
      <button class="btn" aria-label="Bulan berikutnya" @click="shift(1)">→</button>
    </div>
  </header>
  <p v-if="error" class="notice" role="alert">{{ error }}</p>
  <div class="grid" :aria-busy="loading">
    <div v-for="n in ['Sen', 'Sel', 'Rab', 'Kam', 'Jum', 'Sab', 'Min']" :key="n" class="dow">{{ n }}</div>
    <section v-for="d in days" :key="dayKey(d)" class="day"
      :class="{ out: d.getMonth() !== month.getMonth(), today: dayKey(d) === today, over: over === dayKey(d), empty: !byDay.has(dayKey(d)) }"
      @dragover="!past(d) && ($event.preventDefault(), over = dayKey(d))" @dragleave="over = ''" @drop.prevent="drop(d)">
      <div class="num">
        <time :datetime="dayKey(d)"><span class="wd">{{ d.toLocaleDateString('id-ID', { weekday: 'long' }) }} </span>{{ d.getDate() }}</time>
        <RouterLink v-if="!past(d)" class="add" :to="`/compose?date=${dayKey(d)}`" :aria-label="`Tulis post untuk ${dayKey(d)}`">+</RouterLink>
      </div>
      <RouterLink v-for="p in byDay.get(dayKey(d))" :key="p.id" :to="`/posts/${p.id}`" class="chip" :class="postStatus(p)" :title="statusLabel[postStatus(p)]"
        :draggable="editable(p)" @dragstart="dragging = p" @dragend="dragging = null; over = ''">
        <span class="meta"><time>{{ time(p.scheduled_at) }}</time><PlatformBadge v-for="t in p.targets" :id="t.provider" :key="t.id" /></span>
        <span class="text">{{ p.content || p.media[0]?.filename || 'Tanpa teks' }}</span>
        <StatusTag v-if="postStatus(p) !== 'scheduled'" :status="postStatus(p)" />
      </RouterLink>
    </section>
  </div>
  <p v-if="!loading && !posts.length && !error" class="muted hint">Belum ada post di bulan ini. Klik + pada sebuah tanggal untuk mulai menulis.</p>
</template>

<style scoped>
.month::first-letter { text-transform: uppercase; }
.notice { margin-bottom: 1rem; }
.grid { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: 1px; background: var(--line); border: 1px solid var(--line); border-radius: var(--radius); overflow: hidden; }
.dow { background: var(--sunk); padding: 0.4rem 0.6rem; font-size: 0.82rem; font-weight: 600; color: var(--muted); }
.day { background: var(--panel); min-height: 118px; padding: 0.4rem; display: grid; gap: 0.35rem; align-content: start; }
.day.out { background: var(--bg); }
.day.out .num { opacity: 0.55; }
.day.over { box-shadow: inset 0 0 0 2px var(--signal); }
.num { display: flex; justify-content: space-between; align-items: center; min-height: 26px; font-variant-numeric: tabular-nums; font-size: 0.88rem; padding-left: 0.2rem; }
.today .num time { font-weight: 800; color: var(--signal); }
.wd { display: none; }
.add { width: 26px; height: 26px; display: grid; place-items: center; border-radius: 6px; text-decoration: none; color: var(--muted); }
.add:hover { background: var(--sunk); color: var(--ink); }
.chip { display: grid; gap: 0.2rem; padding: 0.35rem 0.45rem; border-radius: 6px; background: var(--sunk); text-decoration: none; font-size: 0.82rem; }
.chip[draggable='true'] { cursor: grab; }
.chip.failed, .chip.uncertain { box-shadow: inset 0 0 0 1px var(--bad); }
.chip.draft { background: none; box-shadow: inset 0 0 0 1px var(--line); }
.meta { display: flex; flex-wrap: wrap; align-items: center; gap: 0.2rem; }
.meta time { font-variant-numeric: tabular-nums; font-weight: 700; margin-right: 0.15rem; }
.text { overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; }
.hint { margin-top: 1rem; }
@media (max-width: 760px) {
  .grid { grid-template-columns: minmax(0, 1fr); }
  .dow, .day.out, .day.empty:not(.today) { display: none; }
  .day { min-height: 0; }
  .wd { display: inline; margin-right: 0.35ch; }
  .add { width: 40px; height: 40px; }
}
</style>
