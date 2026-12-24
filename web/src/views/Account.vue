<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import GoogleMark from '../components/GoogleMark.vue'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import Skeleton from '../components/Skeleton.vue'
import { api, message, session } from '../api'
import { ask } from '../confirm'
import { googleError } from '../google'

const others = ref<number | null>(null)
const loadError = ref('')
const form = reactive({ current: '', new: '' })
const busy = ref(false)
const error = ref('')
const saved = ref(false)
const devicesError = ref('')
const onlyUser = ref(false)
const hasPassword = ref(true)
const google = ref(false)
const googleReady = ref(false)
const back = useRoute().query.google
const googleProblem = ref(googleError(back))
const linking = ref(false)
const linkPassword = ref('')
const password = ref('')
const deleting = ref(false)
const deleteError = ref('')

async function load() {
  loadError.value = ''
  try {
    const a = await api<{ other_sessions: number; only_user: boolean; has_password: boolean; google: boolean }>('GET', '/account')
    others.value = a.other_sessions
    onlyUser.value = a.only_user
    hasPassword.value = a.has_password
    google.value = a.google
    googleReady.value = (await api<{ google: boolean }>('GET', '/setup')).google
  } catch (e) { loadError.value = message(e) }
}
onMounted(load)

async function change() {
  busy.value = true
  error.value = ''
  saved.value = false
  try { await api('POST', '/account/password', form); form.current = form.new = ''; saved.value = true; await load() }
  catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function logoutOthers() {
  if (!(await ask({ title: 'Keluarkan perangkat lain?', text: 'Perangkat itu harus masuk lagi. Perangkat ini tetap masuk.', action: 'Keluarkan', danger: true }))) return
  devicesError.value = ''
  try { await api('POST', '/account/logout-others'); await load() } catch (e) { devicesError.value = message(e) }
}
async function link() {
  linking.value = true
  googleProblem.value = ''
  try { location.href = (await api<{ url: string }>('POST', '/account/google/link', { password: linkPassword.value })).url }
  catch (e) { googleProblem.value = message(e); linking.value = false }
}
async function unlink() {
  if (!(await ask({ title: 'Putuskan akun Google?', text: 'Setelah ini Anda masuk dengan email dan kata sandi.', action: 'Putuskan', danger: true }))) return
  googleProblem.value = ''
  try { await api('POST', '/account/google/unlink'); await load() } catch (e) { googleProblem.value = message(e) }
}
async function remove() {
  const open = onlyUser.value ? ' Anda satu-satunya pengguna, jadi setelah ini siapa pun yang membuka alamat Siar bisa mendaftar sebagai pemilik.' : ''
  if (!(await ask({ title: 'Hapus akun ini?', text: `Semua data dan post terjadwal dihapus permanen.${open}`, action: 'Hapus akun', danger: true }))) return
  deleting.value = true
  deleteError.value = ''
  try { await api('POST', '/account/delete', { password: password.value }); session.user = null }
  catch (e) { deleteError.value = message(e) } finally { deleting.value = false }
}
</script>

<template>
  <div class="col page">
    <header class="head"><h1>Akun</h1></header>

    <section>
      <h2>{{ hasPassword ? 'Ganti kata sandi' : 'Buat kata sandi' }}</h2>
      <form class="card pad stack" @submit.prevent="change">
        <input type="email" :value="session.user?.email" autocomplete="username" hidden />
        <label v-if="hasPassword" class="field">Kata sandi saat ini<input v-model="form.current" class="input" type="password" required autocomplete="current-password" /></label>
        <label class="field">Kata sandi baru<input v-model="form.new" class="input" type="password" required minlength="10" maxlength="72" autocomplete="new-password" /><span class="muted small">Minimal 10 karakter</span></label>
        <p v-if="error" class="error" role="alert">{{ error }}</p>
        <p v-if="saved" class="done" role="status"><Icon name="check" />Kata sandi disimpan. Perangkat lain sudah dikeluarkan.</p>
        <button class="btn primary" :disabled="busy">{{ hasPassword ? 'Ganti kata sandi' : 'Buat kata sandi' }}</button>
      </form>
    </section>

    <section v-if="googleReady || google">
      <h2>Masuk dengan Google</h2>
      <div v-if="google" class="card pad line">
        <p class="mark"><GoogleMark />Akun Google terhubung</p>
        <button v-if="hasPassword" class="btn pill danger" @click="unlink">Putuskan</button>
      </div>
      <form v-else class="card pad stack" @submit.prevent="link">
        <p class="muted">Hubungkan akun Google supaya bisa masuk tanpa mengetik kata sandi.</p>
        <label class="field">Kata sandi Siar<input v-model="linkPassword" class="input" type="password" required autocomplete="current-password" /></label>
        <button class="btn" :disabled="linking"><GoogleMark />Hubungkan Google</button>
      </form>
      <p v-if="googleProblem" class="error after" role="alert">{{ googleProblem }}</p>
    </section>

    <section>
      <h2>Perangkat lain</h2>
      <Failed v-if="loadError" :text="loadError" @retry="load" />
      <Skeleton v-else-if="others === null" :rows="1" />
      <div v-else class="card pad line">
        <p>{{ others ? `${others} sesi lain masih masuk` : 'Hanya perangkat ini yang masuk' }}</p>
        <button v-if="others" class="btn pill danger" @click="logoutOthers">Keluarkan</button>
      </div>
      <p v-if="devicesError" class="error after" role="alert">{{ devicesError }}</p>
      <p class="muted small after">Token asisten AI tidak ikut dicabut. Kelola di <RouterLink to="/assistant">Asisten AI</RouterLink>.</p>
    </section>

    <section>
      <h2>Hapus akun</h2>
      <form class="card pad stack" @submit.prevent="remove">
        <p class="muted">Kanal, post, media, aturan balasan, dan pengaturan AI ikut terhapus dan tidak bisa dikembalikan. Post yang sudah terbit tetap ada di platformnya.</p>
        <label v-if="hasPassword" class="field">Kata sandi<input v-model="password" class="input" type="password" required autocomplete="current-password" /></label>
        <p v-if="deleteError" class="error" role="alert">{{ deleteError }}</p>
        <button class="btn danger" :disabled="deleting">Hapus akun</button>
      </form>
    </section>
  </div>
</template>

<style scoped>
.col { max-width: 560px; margin: 0 auto; }
section + section { margin-top: 32px; }
section > h2 { margin-bottom: 12px; }
.line { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.done { display: flex; align-items: center; gap: 6px; color: var(--green-11); }
.mark { display: flex; align-items: center; gap: 10px; }
.after { margin-top: 12px; }
@media (min-width: 768px) { form .btn { justify-self: start; } }
</style>
