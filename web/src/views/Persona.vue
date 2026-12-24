<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import AIProvider from '../components/AIProvider.vue'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import Skeleton from '../components/Skeleton.vue'
import { api, message, stream, type Channel, type Persona } from '../api'

const route = useRoute()
const channels = ref<Channel[]>([])
const channel = ref('')
const saved = ref<Persona | null>(null)
const loading = ref(true)
const loadError = ref('')
const error = ref('')
const busy = ref(false)
const learning = ref(false)
const step = ref('')
const done = ref(false)
const form = reactive({ persona: '', facts: '', pasted: '' })
const comment = ref('')
const trying = ref(false)
const tryError = ref('')
const draft = ref<{ text: string; reason: string } | null>(null)

// Persona yang belum diubah tetap mengikuti hasil belajar terbaru.
const custom = computed(() => !!form.persona.trim() && form.persona.trim() !== saved.value?.learned)
const path = computed(() => `/channels/${channel.value}/persona`)
const body = () => ({ custom: custom.value, persona: custom.value ? form.persona : '', facts: form.facts, pasted: form.pasted.split('\n') })

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    channels.value = (await api<Channel[]>('GET', '/channels')).filter((c) => c.replies === 'ready' && c.status === 'active')
    channel.value ||= channels.value.find((c) => c.id === route.query.channel)?.id ?? channels.value[0]?.id ?? ''
    if (!channel.value) return
    const p = saved.value = await api<Persona>('GET', path.value)
    Object.assign(form, { persona: p.custom ? p.persona : p.learned, facts: p.facts, pasted: p.pasted.join('\n') })
    draft.value = null
    done.value = false
    if (p.ready && !p.learned_at) learn()
  } catch (e) { loadError.value = message(e) } finally { loading.value = false }
}
onMounted(load)

// Gaya langsung dipelajari begitu layanan AI pertama kali siap.
function ready(on: boolean) {
  if (!saved.value || saved.value.ready === on) return
  saved.value.ready = on
  if (on && !saved.value.learned_at) learn()
}
async function learn() {
  learning.value = true
  step.value = 'Menghubungi server…'
  error.value = ''
  const at = channel.value, kept = custom.value
  try {
    const p = await stream<Persona>(`${path.value}/learn`, (text) => { step.value = text })
    if (at !== channel.value) return
    saved.value = p
    if (!kept) form.persona = p.learned
  } catch (e) { error.value = message(e) } finally { learning.value = false }
}
async function save(relearn = false) {
  error.value = ''
  busy.value = true
  const before = saved.value!.pasted.join('\n')
  try {
    const p = saved.value = await api<Persona>('PUT', path.value, body())
    form.pasted = p.pasted.join('\n')
    done.value = true
    if (p.ready && (relearn || form.pasted !== before)) await learn()
  } catch (e) { error.value = message(e) } finally { busy.value = false }
}
function reset() {
  form.persona = saved.value!.learned
  done.value = false
}
async function attempt() {
  trying.value = true
  tryError.value = ''
  draft.value = null
  try { draft.value = await api('POST', `${path.value}/try`, { ...body(), comment: comment.value }) } catch (e) { tryError.value = message(e) } finally { trying.value = false }
}

const account = computed(() => channels.value.find((c) => c.id === channel.value))
const origin = computed(() => {
  const p = saved.value!, replies = p.examples.length + p.pasted.length
  const parts = [replies && `${replies} balasan komentar`, p.dms && `${p.dms} DM`, p.captions && `${p.captions} caption`].filter(Boolean)
  if (!parts.length) return 'Belum ada tulisan Anda yang bisa dipelajari, jadi bawaannya memakai gaya umum.'
  const missing = [!replies && 'balasan komentar', account.value?.dm && !p.dms && 'DM'].filter(Boolean).join(' dan ')
  return `Bawaan dipelajari dari ${new Intl.ListFormat('id-ID').format(parts as string[])} Anda.${missing ? ` Belum ada ${missing} yang bisa dibaca dari akun ini.` : ''}`
})
</script>

<template>
  <div class="col page">
    <RouterLink to="/replies" class="up wide"><Icon name="prev" />Balas otomatis</RouterLink>
    <header class="head"><h1>Balasan AI</h1></header>
    <Failed v-if="loadError" :text="loadError" @retry="load" />
    <Skeleton v-else-if="loading" :rows="3" />
    <div v-else-if="!saved" class="empty"><strong>Belum ada akun yang siap</strong><span>Beri izin membaca komentar di halaman Balas otomatis.</span></div>
    <template v-else>
      <AIProvider class="service" @change="ready" />
      <form v-if="saved.ready" class="stack form" @submit.prevent="save()" @input="done = false">
        <label v-if="channels.length > 1" class="field">Akun
          <select v-model="channel" class="input" @change="load"><option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}{{ c.username ? ` (@${c.username})` : '' }}</option></select>
        </label>

        <section class="card pad stack tight">
          <div><h2>Persona</h2><p class="muted small">Cara AI berbicara saat membalas. Ubah sesuka Anda.</p></div>
          <p v-if="learning" class="muted" role="status">{{ step }}</p>
          <textarea v-if="!learning || form.persona" v-model="form.persona" class="input tall" aria-label="Persona" maxlength="3000" :disabled="learning" placeholder="Santai dan hangat. Pakai aku dan kak. Jawab satu kalimat, boleh pakai 🙌." />
          <p v-if="saved.learned_at" class="muted small">{{ origin }}</p>
          <div class="row"><button v-if="custom && saved.learned_at" type="button" class="btn pill" @click="reset">Kembalikan ke bawaan</button><button type="button" class="btn pill" :disabled="busy || learning" @click="save(true)">{{ learning ? 'Mempelajari…' : saved.learned_at ? 'Pelajari lagi' : 'Pelajari gaya saya' }}</button></div>
          <p class="muted small">Saat mempelajari, Siar mengirim balasan, DM, dan caption yang Anda tulis ke layanan AI Anda. Pesan lawan bicara tidak dikirim, dan DM berisi nomor, tautan, atau sandi dilewati.</p>
        </section>

        <label class="field">Contoh balasan Anda<textarea v-model="form.pasted" class="input" placeholder="makasih yaa kak 🙌&#10;udah aku dm yaa, cek ya" /><span class="muted small">Satu balasan per baris. Contoh ini didahulukan dari balasan yang dibaca Siar.</span></label>
        <label class="field">Info yang boleh dijawab AI<textarea v-model="form.facts" class="input" maxlength="5000" placeholder="Kelas mulai 10 Januari, harga Rp150.000, daftar di https://…" /><span class="muted small">AI melewati pertanyaan yang jawabannya tidak ada di sini atau di caption.</span></label>

        <p v-if="error" class="error" role="alert">{{ error }}</p>
        <div class="actions"><button class="btn primary" :disabled="busy || learning">Simpan</button><span v-if="done && !busy && !learning" class="muted small" role="status">Tersimpan</span></div>
      </form>

      <form v-if="saved.ready" class="card pad stack tight try" @submit.prevent="attempt">
        <div><h2>Coba dulu</h2><p class="muted small">Memakai isian di atas. Tidak ada yang diterbitkan.</p></div>
        <div class="ask"><input v-model="comment" class="input" aria-label="Contoh komentar" placeholder="Kak, ini pakai apa?" maxlength="2200" required /><button class="btn" :disabled="trying || learning">{{ trying ? 'Menulis…' : 'Lihat balasan' }}</button></div>
        <p v-if="tryError" class="error small" role="alert">{{ tryError }}</p>
        <div v-if="draft" aria-live="polite"><p v-if="draft.text" class="learned">{{ draft.text }}</p><p v-else class="muted">Dilewati: {{ draft.reason }}</p></div>
      </form>
    </template>
  </div>
</template>

<style scoped>
.col { max-width: 640px; margin: 0 auto; }
.up { display: inline-flex; align-items: center; gap: 4px; margin-bottom: 12px; color: var(--ink-11); text-decoration: none; }
.service { margin-bottom: 32px; }
.form { gap: 24px; }
.tight { gap: 12px; justify-items: start; }
.tight > .input, .tight > .ask { width: 100%; }
.tall { min-height: 140px; }
.learned { white-space: pre-wrap; overflow-wrap: anywhere; }
.actions { display: flex; align-items: center; gap: 12px; }
.try { margin-top: 32px; }
.ask { display: flex; gap: 8px; }
.ask .input { flex: 1; }
.ask .btn { flex: none; }
@media (max-width: 767px) { .wide { display: none; } .actions, .ask { display: grid; } }
</style>
