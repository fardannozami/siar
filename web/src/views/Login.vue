<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, message, session, type User } from '../api'

const router = useRouter()
const setup = ref({ registration: false, first_run: false })
const registering = ref(false)
const form = reactive({ name: '', email: '', password: '' })
const error = ref('')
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
    <form class="panel stack" @submit.prevent="submit">
      <img src="/icon.svg" alt="" width="44" height="44" />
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
      <button v-if="setup.registration && !setup.first_run" type="button" class="link" @click="registering = !registering">{{ registering ? 'Sudah punya akun? Masuk' : 'Belum punya akun? Daftar' }}</button>
    </form>
  </main>
</template>

<style scoped>
.login { min-height: 100dvh; display: grid; place-items: center; margin: auto; }
form { width: min(390px, 100%); padding: 1.8rem; }
</style>
