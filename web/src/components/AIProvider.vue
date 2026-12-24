<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import Failed from './Failed.vue'
import Skeleton from './Skeleton.vue'
import { api, message } from '../api'
import { ask } from '../confirm'

interface Settings { provider: string; base_url: string; model: string; key_hint: string; models?: { id: string; free: boolean }[] }

const emit = defineEmits<{ change: [ready: boolean] }>()
const services = [
  { id: 'gemini', label: 'Google Gemini (ada paket gratis)', name: 'Google Gemini', link: 'https://aistudio.google.com/apikey', note: 'Pada paket gratis, Google boleh memakai isi komentar dan caption untuk melatih produknya.' },
  { id: 'groq', label: 'Groq (ada paket gratis)', name: 'Groq', link: 'https://console.groq.com/keys', note: '' },
  { id: 'openrouter', label: 'OpenRouter (ada model gratis)', name: 'OpenRouter', link: 'https://openrouter.ai/settings/keys', note: 'Model gratis punya batas harian, dan sebagian penyedianya menyimpan isi permintaan.' },
  { id: 'mistral', label: 'Mistral', name: 'Mistral', link: 'https://console.mistral.ai/api-keys', note: '' },
  { id: 'claude', label: 'Claude (berbayar)', name: 'Claude', link: 'https://platform.claude.com/settings/keys', note: 'Butuh saldo API. Langganan Claude tidak bisa dipakai di sini.' },
  { id: 'openai', label: 'OpenAI (berbayar)', name: 'OpenAI', link: 'https://platform.openai.com/api-keys', note: 'Butuh saldo API. Langganan ChatGPT atau Codex tidak bisa dipakai di sini.' },
  { id: 'other', label: 'Lainnya, kompatibel OpenAI', name: 'Layanan lain', link: '', note: '' },
]
const saved = ref<Settings | null>(null)
const loadError = ref('')
const error = ref('')
const busy = ref(false)
const editing = ref(false)
const form = reactive({ provider: 'gemini', base_url: '', key: '' })
const service = computed(() => services.find((s) => s.id === form.provider)!)
const name = computed(() => services.find((s) => s.id === saved.value?.provider)?.name ?? '')
const same = computed(() => form.provider === saved.value?.provider && form.base_url === saved.value?.base_url)
const free = computed(() => saved.value?.models?.filter((m) => m.free) ?? [])
const paid = computed(() => saved.value?.models?.filter((m) => !m.free) ?? [])

function take(s: Settings) {
  saved.value = s
  if (s.provider) Object.assign(form, { provider: s.provider, base_url: s.base_url, key: '' })
  emit('change', !!s.provider && !!s.model)
}
async function load() {
  loadError.value = ''
  try { take(await api<Settings>('GET', '/ai')) } catch (e) { loadError.value = message(e); return }
  if (saved.value!.provider && !saved.value!.model) await models()
}
onMounted(load)
async function models() {
  error.value = ''
  busy.value = true
  try { take(await api('GET', '/ai/models')) } catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function edit() {
  editing.value = true
  if (!saved.value?.models) await models()
}
async function connect() {
  error.value = ''
  busy.value = true
  try { take(await api('PUT', '/ai', { ...form, model: same.value ? saved.value?.model : '' })); editing.value = !saved.value!.model } catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function choose(e: Event) {
  const model = (e.target as HTMLSelectElement).value
  error.value = ''
  busy.value = true
  try { take(await api('PUT', '/ai', { provider: saved.value!.provider, base_url: saved.value!.base_url, model })); editing.value = false } catch (x) { error.value = message(x) } finally { busy.value = false }
}
async function remove() {
  if (!(await ask({ title: 'Hapus kunci API?', text: 'Balasan AI berhenti sampai Anda memasukkan kunci lagi. Kuncinya tetap berlaku di layanan asalnya.', action: 'Hapus', danger: true }))) return
  try { await api('DELETE', '/ai'); editing.value = false; take({ provider: '', base_url: '', model: '', key_hint: '' }) } catch (e) { error.value = message(e) }
}
</script>

<template>
  <section class="card pad stack box">
    <h2>Layanan AI</h2>
    <Failed v-if="loadError" :text="loadError" @retry="load" />
    <Skeleton v-else-if="!saved" :rows="1" />
    <template v-else>
      <div v-if="saved.provider && !editing" class="now">
        <div class="who"><p>{{ name }}</p><p class="muted small">{{ saved.model || 'Pilih model dulu' }}</p></div>
        <button type="button" class="btn pill" @click="edit">Ubah</button>
      </div>
      <p v-if="!saved.provider" class="muted">Masukkan kunci API Anda sendiri. Kuncinya dienkripsi dan tidak ditampilkan lagi. Komentar, caption, dan contoh balasan dikirim ke layanan yang Anda pilih.</p>

      <label v-if="saved.models && (editing || !saved.model)" class="field">Model
        <select class="input" :value="saved.model" :disabled="busy" @change="choose">
          <option value="" disabled>Pilih model</option>
          <template v-if="free.length"><optgroup label="Gratis"><option v-for="m in free" :key="m.id">{{ m.id }}</option></optgroup><optgroup label="Berbayar"><option v-for="m in paid" :key="m.id">{{ m.id }}</option></optgroup></template>
          <option v-for="m in paid" v-else :key="m.id">{{ m.id }}</option>
        </select>
      </label>

      <form v-if="!saved.provider || editing" class="stack inner" @submit.prevent="connect">
        <label class="field">Layanan<select v-model="form.provider" class="input"><option v-for="s in services" :key="s.id" :value="s.id">{{ s.label }}</option></select></label>
        <label v-if="form.provider === 'other'" class="field">Alamat API<input v-model.trim="form.base_url" class="input" type="url" placeholder="https://contoh.com/v1" required autocapitalize="off" /></label>
        <label class="field">Kunci API<input v-model.trim="form.key" class="input" type="password" autocomplete="off" :required="form.provider !== 'other' && !same" :placeholder="same && saved.key_hint ? `Tersimpan, berakhiran ${saved.key_hint}` : ''" /></label>
        <p v-if="service.link || service.note" class="muted small"><a v-if="service.link" :href="service.link" target="_blank" rel="noopener">Buat kunci di {{ service.name }}</a><template v-if="service.link">. </template>{{ service.note }}</p>
        <div class="row"><button class="btn" :class="{ primary: !saved.provider }" :disabled="busy">{{ busy ? 'Memeriksa…' : saved.provider ? 'Simpan layanan' : 'Hubungkan' }}</button><button v-if="saved.provider" type="button" class="btn" @click="editing = false; error = ''">Tutup</button><button v-if="saved.provider" type="button" class="btn danger" @click="remove">Hapus kunci</button></div>
      </form>
      <p v-if="error" class="error small" role="alert">{{ error }}</p>
    </template>
  </section>
</template>

<style scoped>
.box, .inner { gap: 16px; }
.now { display: flex; align-items: center; gap: 12px; }
.who { flex: 1; min-width: 0; overflow-wrap: anywhere; }
</style>
