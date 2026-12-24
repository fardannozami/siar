<script setup lang="ts">
import { watch } from 'vue'
import { useRouter } from 'vue-router'
import { api, session } from './api'

const router = useRouter()
watch(() => session.user, (u) => { if (!u && session.loaded) router.push('/login') })

async function logout() {
  await api('POST', '/auth/logout').catch(() => {})
  session.user = null
}
</script>

<template>
  <div v-if="session.user" class="shell">
    <nav class="side" aria-label="Utama">
      <RouterLink to="/" class="brand"><img src="/icon.svg" alt="" width="28" height="28" />Siar</RouterLink>
      <RouterLink to="/compose" class="btn primary">Tulis post</RouterLink>
      <div class="links">
        <RouterLink to="/">Kalender</RouterLink>
        <RouterLink to="/queue">Antrean</RouterLink>
        <RouterLink to="/channels">Kanal</RouterLink>
      </div>
      <div class="me">
        <span>{{ session.user.name }}</span>
        <button class="link" @click="logout">Keluar</button>
      </div>
    </nav>
    <main><RouterView :key="$route.path" /></main>
  </div>
  <RouterView v-else />
</template>
