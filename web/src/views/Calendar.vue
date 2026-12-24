<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import MonthPicker from '../components/MonthPicker.vue'
import Overview from '../components/Overview.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import PostRow from '../components/PostRow.vue'
import Skeleton from '../components/Skeleton.vue'
import StatusTag from '../components/StatusTag.vue'
import { api, dayKey, editable, longDay as dayName, message, postStatus, recentPosts, statusLabel, time, type Channel, type Post } from '../api'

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
const title = computed(() => month.value.toLocaleDateString('id-ID', { month: 'long', year: month.value.getFullYear() === now.getFullYear() ? undefined : 'numeric' }))
const today = dayKey(now)
const past = (d: Date) => dayKey(d) < today

// Tampilan HP: daftar post untuk satu hari terpilih.
const startOf = (m: Date) => (dayKey(m).slice(0, 7) === today.slice(0, 7) ? today : dayKey(m))
const picked = ref(today)
const day = computed(() => new Date(`${picked.value}T00:00`))
const dayPosts = computed(() => byDay.value.get(picked.value) ?? [])

const recent = ref<Post[]>([])
const channels = ref<Channel[]>([])
const ready = ref(false) // ringkasan dan kalender muncul bersamaan supaya tidak bergeser

let seq = 0
async function load() {
  const id = ++seq
  const from = days.value[0]!, last = days.value.at(-1)!
  const to = new Date(last.getFullYear(), last.getMonth(), last.getDate() + 1)
  try {
    const [r, all, cs] = await Promise.all([api<Post[]>('GET', `/posts?from=${from.toISOString()}&to=${to.toISOString()}`), recentPosts(), api<Channel[]>('GET', '/channels')])
    if (id === seq) { posts.value = r; recent.value = all; channels.value = cs; error.value = ''; ready.value = true }
  } catch (e) { if (id === seq) error.value = message(e) } finally { loading.value = false }
}
watch(month, load)
let timer = 0
onMounted(() => { load(); timer = window.setInterval(() => !dragging.value && load(), 15000) })
onUnmounted(() => clearInterval(timer))

function show(m: Date) {
  month.value = m
  picked.value = startOf(m)
}
const shift = (n: number) => show(new Date(month.value.getFullYear(), month.value.getMonth() + n, 1))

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
  <Failed v-if="!ready && error" :text="error" @retry="load" />
  <Skeleton v-else-if="!ready" :rows="5" />
  <div v-else class="page">
  <Overview :posts="recent" :channels="channels" />
  <header class="head">
    <h1 class="title">{{ title }}</h1>
    <div class="row turn">
      <button class="btn pill icon" aria-label="Bulan sebelumnya" @click="shift(-1)"><Icon name="prev" /></button>
      <button class="btn pill" @click="show(new Date(now.getFullYear(), now.getMonth(), 1))">Hari ini</button>
      <button class="btn pill icon" aria-label="Bulan berikutnya" @click="shift(1)"><Icon name="next" /></button>
    </div>
  </header>
  <p v-if="error" class="notice" role="alert">{{ error }}</p>

  <div class="phone">
    <MonthPicker v-model="picked" :days="days" :month="month" :by-day="byDay" :today="today" />
    <section :aria-busy="loading">
      <div class="head dayhead">
        <h2>{{ dayName(day) }}</h2>
        <RouterLink v-if="!past(day)" class="btn pill" :to="`/compose?date=${picked}`" :aria-label="`Tulis post untuk ${dayName(day)}`"><Icon name="plus" />Tambah</RouterLink>
      </div>
      <div v-if="dayPosts.length" class="card rows"><PostRow v-for="p in dayPosts" :key="p.id" :post="p" /></div>
      <div v-else-if="!loading" class="empty"><Icon name="calendar" :size="24" />
        <strong>Tidak ada post</strong><span v-if="!past(day)">Ketuk Tambah untuk mengisi hari ini.</span></div>
    </section>
  </div>

  <div class="grid" :aria-busy="loading">
    <div v-for="n in ['Senin', 'Selasa', 'Rabu', 'Kamis', 'Jumat', 'Sabtu', 'Minggu']" :key="n" class="dow">{{ n }}</div>
    <section v-for="d in days" :key="dayKey(d)" class="day"
      :class="{ out: d.getMonth() !== month.getMonth(), today: dayKey(d) === today, over: over === dayKey(d) }"
      @dragover="!past(d) && ($event.preventDefault(), over = dayKey(d))" @dragleave="over = ''" @drop.prevent="drop(d)">
      <div class="top">
        <time class="num" :datetime="dayKey(d)">{{ d.getDate() }}</time>
        <RouterLink v-if="!past(d)" class="add" :to="`/compose?date=${dayKey(d)}`" :aria-label="`Tulis post untuk ${dayName(d)}`"><Icon name="plus" /></RouterLink>
      </div>
      <RouterLink v-for="p in byDay.get(dayKey(d))" :key="p.id" :to="`/posts/${p.id}`" class="chip" :class="postStatus(p)" :title="statusLabel[postStatus(p)]"
        :draggable="editable(p)" @dragstart="dragging = p" @dragend="dragging = null; over = ''">
        <span class="meta"><time class="num">{{ time(p.scheduled_at) }}</time><PlatformBadge v-for="t in p.targets" :id="t.provider" :key="t.id" /></span>
        <span class="text">{{ p.content || p.media[0]?.filename || 'Tanpa teks' }}</span>
        <StatusTag v-if="postStatus(p) !== 'scheduled'" :status="postStatus(p)" />
      </RouterLink>
    </section>
  </div>
  </div>
</template>

<style scoped>
.notice { margin-bottom: 20px; }
.title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.turn { flex-wrap: nowrap; flex: none; }
.phone { display: none; }
.grid { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: .5px; background: var(--line); border: .5px solid var(--line); border-radius: var(--r-card); box-shadow: var(--shadow-table); overflow: hidden; }
.dow { padding: 8px 12px; background: var(--card); color: var(--ink-11); }
.day { display: grid; grid-template-columns: minmax(0, 1fr); gap: 6px; align-content: start; min-height: 112px; padding: 6px; background: var(--card); }
.day.out { background: var(--ink-2); }
.day.over { background: var(--ink-3); }
.top { display: flex; justify-content: space-between; align-items: center; height: 24px; }
.top time { display: grid; place-items: center; min-width: 24px; height: 24px; border-radius: 99px; color: var(--ink-11); }
.out .top time { color: var(--ink-10); }
.today .top time { background: var(--ink-12); color: var(--ink-1); }
.add { display: grid; place-items: center; width: 24px; height: 24px; border-radius: var(--r); color: var(--ink-10); transition: background-color .15s var(--ease), scale .15s var(--ease); }
.add:hover { background: var(--ink-3); color: var(--ink-12); }
.add:active { scale: .92; }
.chip { display: grid; justify-items: start; gap: 4px; padding: 8px; border-radius: var(--r); background: var(--chip, var(--card)); box-shadow: var(--shadow-button); font-size: 12px; line-height: 16px; text-decoration: none; transition: background-color .15s var(--ease), scale .15s var(--ease); }
.chip:hover { background: var(--ink-2); }
.chip:active { scale: .99; }
.chip[draggable='true'] { cursor: grab; }
.chip.draft { background: var(--ink-2); box-shadow: none; }
.meta { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; color: var(--ink-11); }
.meta time { margin-right: 2px; }
.text { max-width: 100%; overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; }
/* Layar 1x tidak bisa menggambar 0.5px secara merata. */
@media (max-resolution: 1.49dppx) { .grid { gap: 1px; border-width: 1px; } }
:where([data-theme='dark']) .day.out { background: var(--ink-1); }
:where([data-theme='dark']) .chip { --chip: var(--ink-4); }
:where([data-theme='dark']) .chip:hover { background: var(--ink-5); }
:where([data-theme='dark']) .chip.draft { background: var(--ink-3); }
:where([data-theme='dark']) .grid { --shadow-button: 0 0 0 .5px var(--ink-7), 0 1px 2px 0 rgb(0 0 0 / .5); --control: var(--ink-5); }
@media (max-width: 767px) {
  .grid { display: none; }
  .phone { display: block; }
  .head { margin-bottom: 12px; }
  .dayhead { margin: 20px 0 12px; }
}
</style>
