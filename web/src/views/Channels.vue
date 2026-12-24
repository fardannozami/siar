<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import PlatformBadge from '../components/PlatformBadge.vue'
import { api, message, type Channel, type Provider } from '../api'

const route = useRoute()
const providers = ref<Provider[]>([])
const channels = ref<Channel[]>([])
const error = ref((route.query.error as string) ?? '')
const loading = ref(true)

async function load() {
  try { [providers.value, channels.value] = await Promise.all([api<Provider[]>('GET', '/providers'), api<Channel[]>('GET', '/channels')]) }
  catch (e) { error.value = message(e) } finally { loading.value = false }
}
onMounted(load)

async function disconnect(c: Channel) {
  if (!confirm(`Putuskan ${c.name}? Post terjadwal ke kanal ini tidak akan terbit.`)) return
  try { await api('DELETE', `/channels/${c.id}`); await load() } catch (e) { error.value = message(e) }
}
const connectURL = (id: string) => `/api/oauth/${id}/start`
</script>

<template>
  <header class="head"><h1>Kanal</h1></header>
  <p v-if="error" class="notice" role="alert">{{ error }}</p>
  <p v-if="loading" class="muted">Memuat…</p>
  <div v-else class="stack">
    <section v-for="p in providers" :key="p.id" class="panel">
      <div class="head2">
        <h2 class="row"><PlatformBadge :id="p.id" />{{ p.name }}</h2>
        <a v-if="p.configured" class="btn" :href="connectURL(p.id)">Hubungkan akun</a>
        <span v-else class="muted small">Isi {{ p.id.toUpperCase() }}_CLIENT_ID dan _SECRET di server</span>
      </div>
      <div v-for="c in channels.filter((c) => c.provider === p.id)" :key="c.id" class="chan">
        <div>
          <strong>{{ c.name }}</strong> <span v-if="c.username" class="muted">@{{ c.username }}</span>
          <p v-if="c.status === 'needs_reconnect'" class="error small">Izin berakhir. Hubungkan ulang agar post bisa terbit.</p>
        </div>
        <div class="row">
          <a v-if="c.status === 'needs_reconnect'" class="btn primary" :href="connectURL(c.provider)">Hubungkan ulang</a>
          <button class="btn danger" @click="disconnect(c)">Putuskan</button>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.notice { margin-bottom: 1rem; }
.head2, .chan { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 0.8rem; min-height: 40px; }
.chan { margin-top: 0.8rem; padding-top: 0.8rem; border-top: 1px solid var(--line); }
</style>
