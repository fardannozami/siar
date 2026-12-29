<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import ReplyDraftCard from '../components/ReplyDraftCard.vue'
import Segmented from '../components/Segmented.vue'
import Skeleton from '../components/Skeleton.vue'
import { api, message, pending, shortDay, time, type AutoReply, type Channel, type ReplyDraft, type ReplyLog } from '../api'

const rules = ref<AutoReply[]>([])
const log = ref<ReplyLog[]>([])
const channels = ref<Channel[]>([])
const drafts = ref<ReplyDraft[]>([])
const tab = ref('rules')
const loading = ref(true)
const loadError = ref('')
const error = ref('')
let timer = 0
let first = true

async function load() {
  try {
    ;[rules.value, log.value, channels.value, drafts.value] = await Promise.all([api<AutoReply[]>('GET', '/auto-replies'), api<ReplyLog[]>('GET', '/auto-replies/log'), api<Channel[]>('GET', '/channels'), api<ReplyDraft[]>('GET', '/auto-replies/drafts')])
    pending.count = drafts.value.length
    if (first && drafts.value.length) tab.value = 'drafts'
    first = false
    loadError.value = ''
  } catch (e) { loadError.value = message(e) } finally { loading.value = false }
}
onMounted(() => { load(); timer = window.setInterval(load, 15000) })
onUnmounted(() => clearInterval(timer))

const usable = computed(() => channels.value.filter((c) => c.replies && c.status === 'active'))
const ready = computed(() => usable.value.filter((c) => c.replies === 'ready'))
const locked = computed(() => usable.value.filter((c) => c.replies === 'needs_permission'))
const troubled = computed(() => ready.value.filter((c) => c.reply_error && rules.value.some((r) => r.enabled && r.channel_id === c.id)))
const channel = (id: string) => channels.value.find((c) => c.id === id)

const remember = () => sessionStorage.setItem('oauth-from', '/replies')
async function toggle(r: AutoReply) {
  error.value = ''
  try { await api('PUT', `/auto-replies/${r.id}`, { ...r, enabled: !r.enabled }) } catch (e) { error.value = message(e) }
  await load()
}
const title = (r: AutoReply) => r.match === 'any' ? 'Semua komentar' : r.keywords.join(', ')
const actions = (r: AutoReply) => r.ai && !r.auto_send ? `AI menulis draf balasan${r.dm_text ? ' dan DM' : ''}, Anda menyetujui` : [r.ai ? 'Balas dengan AI' : r.comment_replies.length && 'Balas komentar', r.dm_text && 'Kirim DM'].filter(Boolean).join(' dan ').replace('dan Kirim', 'dan kirim')
const who = (l: ReplyLog) => l.author.startsWith('urn:') ? 'Pengguna LinkedIn' : l.author || 'Tanpa nama'
function result(l: ReplyLog): string {
  if (l.status === 'sending') return 'Sedang dikirim…'
  if (l.status === 'skipped') return 'Dilewati AI'
  if (l.status === 'dismissed') return [l.replied && 'Komentar dibalas', 'Draf diabaikan'].filter(Boolean).join(', ')
  if (l.status === 'expired') return 'Draf kedaluwarsa'
  if (l.status === 'retry') return 'Akan dicoba lagi'
  const done = [l.replied && (l.ai ? 'Dibalas AI' : 'Komentar dibalas'), l.dm_sent && 'DM terkirim'].filter(Boolean).join(', ')
  if (l.status === 'sent') return done
  return [done, l.status === 'uncertain' ? 'Perlu dicek' : 'Gagal'].filter(Boolean).join(', ')
}
</script>

<template>
  <div class="col page">
    <header class="head"><h1>Balas otomatis</h1><RouterLink v-if="ready.length && rules.length" to="/replies/new" class="btn primary"><Icon name="plus" />Buat aturan</RouterLink></header>
    <p v-if="error" class="notice" role="alert">{{ error }}</p>
    <Failed v-if="loadError && !channels.length" :text="loadError" @retry="load" />
    <Skeleton v-else-if="loading" :rows="3" />
    <template v-else>
      <p v-for="c in troubled" :key="c.id" class="notice" role="alert">{{ c.name }}: {{ c.reply_error }}</p>

      <div v-if="!usable.length" class="empty"><Icon name="reply" :size="24" /><strong>Hubungkan akun dulu</strong><span>Balasan otomatis bekerja untuk Instagram (akun Business atau Creator), Threads, YouTube, dan halaman perusahaan LinkedIn.</span><RouterLink to="/channels" class="btn go">Buka Kanal</RouterLink></div>
      <section v-if="locked.length" class="card pad stack">
        <div><h2>Beri izin membaca komentar</h2><p class="muted">Siar perlu izin tambahan untuk membaca dan membalas komentar{{ locked.some((c) => c.dm) ? ', serta mengirim DM di Instagram' : '' }}. Izin untuk menerbitkan post tidak berubah.</p></div>
        <a v-for="c in locked" :key="c.id" class="btn" :class="{ primary: !ready.length }" :href="`/api/oauth/${c.provider}/start?replies=1${c.metrics === 'ready' ? '&metrics=1' : ''}`" @click="remember"><PlatformBadge :id="c.provider" />Izinkan @{{ c.username || c.name }}</a>
      </section>

      <Segmented v-if="rules.length || drafts.length" v-model="tab" class="tabs" :options="[{ id: 'drafts', label: 'Perlu disetujui', count: drafts.length }, { id: 'rules', label: 'Aturan dan riwayat' }]" label="Tampilan" />
      <template v-if="tab === 'drafts'">
        <div v-if="drafts.length" class="stack drafts"><ReplyDraftCard v-for="d in drafts" :key="d.id" :draft="d" :channel="channel(d.channel_id)" @done="load" /></div>
        <div v-else class="empty"><Icon name="check" :size="24" /><strong>Tidak ada yang menunggu</strong><span>Draf balasan AI untuk komentar baru akan muncul di sini.</span></div>
        <p v-if="drafts.length" class="muted small foot">Draf yang tidak ditangani dalam 7 hari ditutup tanpa dikirim.</p>
      </template>
      <template v-else>
      <section v-if="rules.length">
        <div class="card rows">
          <div v-for="r in rules" :key="r.id" class="rule" :class="{ off: !r.enabled }">
            <RouterLink :to="`/replies/${r.id}`" class="body">
              <span class="what">{{ title(r) }}</span>
              <span class="muted small">{{ actions(r) }}</span>
              <span class="muted small where"><PlatformBadge v-if="channel(r.channel_id)" :id="channel(r.channel_id)!.provider" /><span>{{ r.media_id ? r.media_label || 'Satu post' : 'Semua post' }}</span></span>
            </RouterLink>
            <input type="checkbox" class="switch" role="switch" :checked="r.enabled" :aria-label="`Aktifkan aturan ${title(r)}`" @click.prevent="toggle(r)" />
          </div>
        </div>
      </section>
      <div v-else-if="ready.length" class="empty"><Icon name="reply" :size="24" /><strong>Belum ada aturan</strong><span>Contoh: komentar berisi "link" dibalas {{ ready.some((c) => c.dm) ? 'dan dikirimi tautan lewat DM' : 'dengan tautannya' }}.</span><RouterLink to="/replies/new" class="btn primary go">Buat aturan</RouterLink></div>

      <RouterLink v-if="ready.length" to="/replies/persona" class="card persona"><Icon name="assistant" /><span class="grow"><span>Balasan AI</span><span class="muted small">Layanan AI, gaya bicara, dan info untuk menjawab komentar</span></span><Icon name="next" /></RouterLink>

      <section v-if="log.length">
        <h2>Riwayat</h2>
        <div class="card rows">
          <div v-for="l in log" :key="l.id" class="entry">
            <div class="line"><span class="who">{{ who(l) }}</span><span class="muted small num">{{ shortDay(new Date(l.created_at)) }}, {{ time(l.created_at) }}</span></div>
            <p class="said">{{ l.comment }}</p>
            <p v-if="l.replied && l.reply_text" class="answer">{{ l.reply_text }}</p>
            <p class="small" :class="['failed', 'uncertain'].includes(l.status) ? 'error' : 'muted'">{{ result(l) }}<template v-if="l.error">. {{ l.error }}</template></p>
          </div>
        </div>
      </section>
      <p v-if="ready.length" class="muted small foot">Komentar diperiksa sekitar sekali semenit di Instagram dan tiap 5 menit sampai 1 jam di platform lain. Tiap orang dibalas sekali per post untuk satu aturan.</p>
      </template>
    </template>
  </div>
</template>

<style scoped>
.col { max-width: 800px; margin: 0 auto; }
.notice { margin-bottom: 20px; }
.tabs { margin-bottom: 20px; }
section + .tabs { margin-top: 32px; }
.drafts { gap: 12px; }
section + section, .persona + section, .empty + section, section + .empty { margin-top: 32px; }
section > h2 { margin-bottom: 12px; }
.go { margin-top: 12px; }
.rule { display: flex; align-items: center; gap: 12px; padding-right: 16px; }
.body { flex: 1; display: grid; gap: 2px; min-width: 0; padding: 14px 0 14px 16px; text-decoration: none; }
.what { overflow-wrap: anywhere; }
.off .what { color: var(--ink-11); }
.where { display: flex; align-items: center; gap: 8px; margin-top: 4px; min-width: 0; }
.where span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.entry { padding: 12px 16px; }
.line { display: flex; justify-content: space-between; gap: 12px; }
.who { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.line .num { flex: none; }
.said { overflow-wrap: anywhere; color: var(--ink-11); }
.answer { margin: 4px 0; padding-left: 10px; border-left: 2px solid var(--ink-6); overflow-wrap: anywhere; }
.persona { display: flex; align-items: center; gap: 12px; margin-top: 20px; padding: 14px 16px; text-decoration: none; }
.persona > svg { color: var(--ink-10); }
.grow { flex: 1; display: grid; gap: 2px; min-width: 0; }
.foot { margin-top: 20px; }
</style>
