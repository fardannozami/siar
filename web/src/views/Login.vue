<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import GoogleMark from '../components/GoogleMark.vue'
import ThemeButton from '../components/ThemeButton.vue'
import { api, message, session, type User } from '../api'
import { googleError } from '../google'

const router = useRouter()
const setup = ref({ registration: false, first_run: false, privacy: false, google: false })
const registering = ref(false)
const form = reactive({ name: '', email: '', password: '' })
const error = ref(googleError(useRoute().query.google))
const busy = ref(false)

onMounted(async () => {
  try {
    setup.value = await api('GET', '/setup')
    registering.value = setup.value.first_run
  } catch (e) { error.value = message(e) }
})

async function submit() {
  busy.value = true
  error.value = ''
  try {
    session.user = await api<User>('POST', registering.value ? '/auth/register' : '/auth/login', form)
    router.push('/')
  } catch (e) { error.value = message(e) } finally { busy.value = false }
}
</script>

<template>
  <main class="login">
    <ThemeButton class="tema" />
    <form class="stack" @submit.prevent="submit">
      <img src="/icon.svg" alt="" width="40" height="40" />
      <div>
        <h1>{{ registering ? 'Buat akun Siar' : 'Masuk ke Siar' }}</h1>
        <p class="muted">{{ setup.first_run ? 'Akun pertama ini menjadi pemilik server.' : 'Jadwalkan sekali, terbit di semua kanal.' }}</p>
      </div>
      <label v-if="registering" class="field">Nama<input v-model="form.name" class="input" required autocomplete="name" /></label>
      <label class="field">Email<input v-model="form.email" class="input" type="email" required autocomplete="email" /></label>
      <label class="field">Kata sandi<input v-model="form.password" class="input" type="password" required :minlength="registering ? 10 : undefined" :autocomplete="registering ? 'new-password' : 'current-password'" />
        <span v-if="registering" class="muted small">Minimal 10 karakter</span></label>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <button class="btn primary" :disabled="busy">{{ registering ? 'Buat akun' : 'Masuk' }}</button>
      <a v-if="setup.google" class="btn" href="/api/auth/google/start"><GoogleMark />Lanjutkan dengan Google</a>
      <button v-if="setup.registration && !setup.first_run" type="button" class="btn" @click="registering = !registering">{{ registering ? 'Sudah punya akun? Masuk' : 'Belum punya akun? Daftar' }}</button>
      <p v-if="setup.privacy" class="privasi muted small"><a href="/terms">Ketentuan layanan</a><a href="/privacy">Kebijakan privasi</a></p>
    </form>
  </main>
</template>

<style scoped>
.login { min-height: 100dvh; display: grid; place-items: center; padding: 20px; }
/* Selektor ganda: mengalahkan position bawaan tombol. */
.login .tema { position: absolute; top: calc(12px + env(safe-area-inset-top)); right: 16px; }
form { width: min(400px, 100%); padding: 32px; border-radius: var(--r-card); background: var(--card); box-shadow: var(--shadow-card); }
img { border-radius: 9px; }
h1 { margin-bottom: 4px; }
.btn { width: 100%; }
.privasi { display: flex; flex-wrap: wrap; gap: 0 20px; justify-self: start; align-self: flex-start; margin: 0 0 -12px; }
.privasi a { padding: 12px 0; }
@media (max-width: 767px) {
  .login { place-items: start stretch; padding-top: calc(48px + env(safe-area-inset-top)); background: var(--surface); }
  form { width: 100%; padding: 0; background: none; box-shadow: none; }
}
</style>
