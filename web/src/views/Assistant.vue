<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import Skeleton from '../components/Skeleton.vue'
import { api, dateTime, message } from '../api'
import { assistants } from '../assistants'
import { ask } from '../confirm'

interface Token { id: string; name: string; read_only: boolean; created_at: string; last_used_at: string | null }

const tokens = ref<Token[]>([])
const loading = ref(true)
const loadError = ref('')
const error = ref('')
const picked = ref(assistants[0]!.id)
const app = computed(() => assistants.find((a) => a.id === picked.value)!)
const custom = ref('')
const access = ref<'full' | 'read'>('full')
const busy = ref(false)
const hasPassword = ref(true)
const password = ref('')
const fresh = ref<(Token & { token: string }) | null>(null)
const copied = ref(false)

async function load() {
  loadError.value = ''
  try {
    const [list, account] = await Promise.all([api<Token[]>('GET', '/tokens'), api<{ has_password: boolean }>('GET', '/account')])
    tokens.value = list
    hasPassword.value = account.has_password
  } catch (e) { loadError.value = message(e) } finally { loading.value = false }
}
onMounted(load)

async function create() {
  busy.value = true
  error.value = ''
  try { fresh.value = await api('POST', '/tokens', { name: picked.value === 'other' ? custom.value : app.value.label, read_only: access.value === 'read', password: password.value }); password.value = ''; copied.value = false; await load() }
  catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function revoke(t: Token) {
  if (!(await ask({ title: `Cabut akses ${t.name}?`, text: 'Asisten yang memakai token ini langsung kehilangan akses ke Siar.', action: 'Cabut', danger: true }))) return
  error.value = ''
  try { await api('DELETE', `/tokens/${t.id}`); if (fresh.value?.id === t.id) fresh.value = null; await load() } catch (e) { error.value = message(e) }
}

const url = `${location.origin}/mcp`
const snippet = computed(() => fresh.value ? app.value.config(url, fresh.value.token) : '')
async function copy() {
  try { await navigator.clipboard.writeText(snippet.value); copied.value = true }
  catch { error.value = 'Browser menolak menyalin. Pilih teksnya lalu salin sendiri.' }
}
</script>

<template>
  <div class="col page">
    <header class="head"><h1>Asisten AI</h1></header>
    <p class="muted intro">Hubungkan Claude Code, Codex, OpenCode, dan asisten lain lewat MCP. Asisten bisa melihat, membuat, menjadwalkan, menerbitkan, dan menghapus post di akun Siar Anda, membalas komentar, mengirim DM Instagram, serta membaca metrik. Pilih akses hanya baca bila asisten cukup melihat dan menganalisis.</p>
    <p v-if="error" class="notice" role="alert">{{ error }}</p>

    <section v-if="fresh" class="card pad stack" aria-live="polite">
      <div><h2>Token {{ fresh.read_only ? 'hanya baca ' : '' }}untuk {{ fresh.name }} sudah siap</h2><p class="muted">Salin sekarang. Token ini tidak akan ditampilkan lagi.</p></div>
      <div>
        <div class="bar"><span>{{ app.where }}</span><button class="btn pill" @click="copy"><Icon v-if="copied" name="check" />{{ copied ? 'Tersalin' : 'Salin' }}</button></div>
        <pre tabindex="0">{{ snippet }}</pre>
        <p v-if="app.note" class="muted small note">{{ app.note }}</p>
      </div>
      <p class="muted">Setelah itu, buka ulang {{ picked === 'other' ? 'aplikasinya' : app.label }} supaya Siar terbaca.</p>
      <button class="btn" @click="fresh = null">Selesai</button>
    </section>
    <form v-else class="card pad new" @submit.prevent="create">
      <label class="field">Aplikasi
        <select v-model="picked" class="input"><option v-for="a in assistants" :key="a.id" :value="a.id">{{ a.label }}</option></select>
      </label>
      <label v-if="picked === 'other'" class="field">Nama aplikasi<input v-model.trim="custom" class="input" required maxlength="60" /></label>
      <label class="field">Akses
        <select v-model="access" class="input"><option value="full">Akses penuh</option><option value="read">Hanya baca</option></select>
      </label>
      <label v-if="hasPassword" class="field">Kata sandi Siar<input v-model="password" class="input" type="password" required autocomplete="current-password" /></label>
      <button class="btn primary" :disabled="busy">Buat token</button>
    </form>

    <section>
      <h2>Akses aktif</h2>
      <Skeleton v-if="loading" :rows="1" />
      <Failed v-else-if="loadError" :text="loadError" @retry="load" />
      <div v-else-if="tokens.length" class="card rows">
        <div v-for="t in tokens" :key="t.id" class="line">
          <div class="who"><p>{{ t.name }}</p><p class="muted small">{{ t.read_only ? 'Hanya baca' : 'Akses penuh' }} · {{ t.last_used_at ? `Terakhir dipakai ${dateTime(t.last_used_at)}` : 'Belum pernah dipakai' }}</p></div>
          <button class="btn pill danger" :aria-label="`Cabut ${t.name}`" @click="revoke(t)">Cabut</button>
        </div>
      </div>
      <p v-else class="muted">Belum ada asisten yang punya akses.</p>
    </section>
  </div>
</template>

<style scoped>
.col { max-width: 800px; margin: 0 auto; }
.head { margin-bottom: 4px; }
.intro { margin-bottom: 24px; max-width: 60ch; }
.notice { margin-bottom: 20px; }
section { margin-top: 32px; }
.notice + section, .intro + section { margin-top: 0; }
section > h2 { margin-bottom: 12px; }
.new { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 12px; }
.new .field { flex: 1 1 180px; min-width: 0; }
.bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 8px; }
pre { margin: 0; padding: 12px; border-radius: var(--r); background: var(--ink-3); font: 12px/18px ui-monospace, monospace; white-space: pre-wrap; overflow-wrap: anywhere; user-select: all; }
.note { margin-top: 8px; }
.line { display: flex; align-items: center; gap: 12px; min-height: 60px; padding: 12px 12px 12px 16px; }
.who { flex: 1; min-width: 0; overflow-wrap: anywhere; }
@media (max-width: 767px) { .new { display: grid; gap: 16px; } }
</style>
