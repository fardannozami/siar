<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import Skeleton from '../components/Skeleton.vue'
import { api, dateTime, message } from '../api'
import { ask } from '../confirm'

interface Token { id: string; name: string; created_at: string; last_used_at: string | null }

const tokens = ref<Token[]>([])
const loading = ref(true)
const loadError = ref('')
const error = ref('')
const name = ref('Claude Code')
const busy = ref(false)
const fresh = ref<(Token & { token: string }) | null>(null)
const copied = ref('')

async function load() {
  loadError.value = ''
  try { tokens.value = await api('GET', '/tokens') } catch (e) { loadError.value = message(e) } finally { loading.value = false }
}
onMounted(load)

async function create() {
  busy.value = true
  error.value = ''
  try { fresh.value = await api('POST', '/tokens', { name: name.value }); copied.value = ''; await load() }
  catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function revoke(t: Token) {
  if (!(await ask({ title: `Cabut akses ${t.name}?`, text: 'Asisten yang memakai token ini langsung kehilangan akses ke Siar.', action: 'Cabut', danger: true }))) return
  error.value = ''
  try { await api('DELETE', `/tokens/${t.id}`); if (fresh.value?.id === t.id) fresh.value = null; await load() } catch (e) { error.value = message(e) }
}

const url = `${location.origin}/mcp`
const snippets = computed(() => fresh.value ? [
  { id: 'claude', label: 'Claude Code, jalankan di terminal', text: `claude mcp add --scope user --transport http siar ${url} --header "Authorization: Bearer ${fresh.value.token}"` },
  { id: 'json', label: 'Aplikasi lain, tempel di pengaturan MCP', text: JSON.stringify({ mcpServers: { siar: { type: 'http', url, headers: { Authorization: `Bearer ${fresh.value.token}` } } } }, null, 2) },
] : [])
async function copy(s: { id: string; text: string }) {
  try { await navigator.clipboard.writeText(s.text); copied.value = s.id }
  catch { error.value = 'Browser menolak menyalin. Pilih teksnya lalu salin sendiri.' }
}
</script>

<template>
  <div class="col page">
    <header class="head"><h1>Asisten AI</h1></header>
    <p class="muted intro">Hubungkan Claude atau asisten lain lewat MCP. Asisten bisa melihat, membuat, menjadwalkan, menerbitkan, dan menghapus post di akun Siar Anda.</p>
    <p v-if="error" class="notice" role="alert">{{ error }}</p>

    <section v-if="fresh" class="card pad stack" aria-live="polite">
      <div><h2>Token untuk {{ fresh.name }} sudah siap</h2><p class="muted">Salin sekarang. Token ini tidak akan ditampilkan lagi.</p></div>
      <div v-for="s in snippets" :key="s.id" class="snippet">
        <div class="bar"><span>{{ s.label }}</span><button class="btn pill" @click="copy(s)"><Icon v-if="copied === s.id" name="check" />{{ copied === s.id ? 'Tersalin' : 'Salin' }}</button></div>
        <pre tabindex="0">{{ s.text }}</pre>
      </div>
      <button class="btn" @click="fresh = null">Selesai</button>
    </section>
    <form v-else class="card pad new" @submit.prevent="create">
      <label class="field">Nama asisten<input v-model.trim="name" class="input" required maxlength="60" /></label>
      <button class="btn primary" :disabled="busy">Buat token</button>
    </form>

    <section>
      <h2>Akses aktif</h2>
      <Skeleton v-if="loading" :rows="1" />
      <Failed v-else-if="loadError" :text="loadError" @retry="load" />
      <div v-else-if="tokens.length" class="card rows">
        <div v-for="t in tokens" :key="t.id" class="line">
          <div class="who"><p>{{ t.name }}</p><p class="muted small">{{ t.last_used_at ? `Terakhir dipakai ${dateTime(t.last_used_at)}` : 'Belum pernah dipakai' }}</p></div>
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
.new { display: flex; align-items: flex-end; gap: 12px; }
.new .field { flex: 1; }
.bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 8px; }
pre { margin: 0; padding: 12px; border-radius: var(--r); background: var(--ink-3); font: 12px/18px ui-monospace, monospace; white-space: pre-wrap; overflow-wrap: anywhere; user-select: all; }
.line { display: flex; align-items: center; gap: 12px; min-height: 60px; padding: 12px 12px 12px 16px; }
.who { flex: 1; min-width: 0; overflow-wrap: anywhere; }
@media (max-width: 767px) { .new { display: grid; gap: 16px; } }
</style>
