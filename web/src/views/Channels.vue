<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import Icon from '../components/Icon.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import { api, message, type Channel, type Provider } from '../api'
import { ask } from '../confirm'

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
  if (!(await ask({ title: `Putuskan ${c.name}?`, text: 'Post terjadwal ke kanal ini tidak akan terbit.', action: 'Putuskan', danger: true }))) return
  try { await api('DELETE', `/channels/${c.id}`); await load() } catch (e) { error.value = message(e) }
}
const ready = computed(() => providers.value.filter((p) => p.configured))
const inactive = computed(() => providers.value.filter((p) => !p.configured))
const connectURL = (id: string) => `/api/oauth/${id}/start`
</script>

<template>
  <div class="col">
    <header class="head"><h1>Kanal</h1></header>
    <p v-if="error" class="notice" role="alert">{{ error }}</p>
    <p v-if="loading" class="muted">Memuat…</p>
    <template v-else>
      <section>
        <div v-if="channels.length" class="card rows">
          <div v-for="c in channels" :key="c.id" class="line" :class="{ broken: c.status === 'needs_reconnect' }">
            <PlatformBadge :id="c.provider" />
            <div class="who"><p>{{ c.name }}</p>
              <p v-if="c.status === 'needs_reconnect'" class="error small">Izin berakhir. Hubungkan ulang agar post bisa terbit.</p>
              <p v-else-if="c.username" class="muted small">@{{ c.username }}</p></div>
            <a v-if="c.status === 'needs_reconnect'" class="btn pill" :href="connectURL(c.provider)">Hubungkan ulang</a>
            <button class="btn pill danger" :aria-label="`Putuskan ${c.name}`" @click="disconnect(c)">Putuskan</button>
          </div>
        </div>
        <div v-else class="empty"><Icon name="channels" :size="24" /><strong>Belum ada akun terhubung</strong><span>Hubungkan satu akun untuk mulai menjadwalkan.</span></div>
      </section>
      <section v-if="ready.length">
        <h2>Tambah akun</h2>
        <div class="card rows">
          <div v-for="p in ready" :key="p.id" class="line"><PlatformBadge :id="p.id" /><p class="who">{{ p.name }}</p><a class="btn pill" :href="connectURL(p.id)" :aria-label="`Hubungkan ${p.name}`">Hubungkan</a></div>
        </div>
      </section>
      <section v-if="inactive.length">
        <h2>Belum aktif</h2>
        <p class="muted small hint">Isi CLIENT_ID dan CLIENT_SECRET platform ini di file .env server, lalu mulai ulang Siar.</p>
        <ul class="chips"><li v-for="p in inactive" :key="p.id"><PlatformBadge :id="p.id" />{{ p.name }}</li></ul>
      </section>
    </template>
  </div>
</template>

<style scoped>
.col { max-width: 800px; margin: 0 auto; }
.notice { margin-bottom: 20px; }
section + section { margin-top: 32px; }
h2 { margin-bottom: 12px; }
.line { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; min-height: 60px; padding: 12px 12px 12px 16px; }
.who { flex: 1 1 120px; min-width: 0; overflow-wrap: anywhere; }
@media (max-width: 767px) { .broken .who { flex-basis: calc(100% - 32px); } .broken .btn { flex: 1; } }
.hint { margin: -8px 0 12px; }
.chips { display: flex; flex-wrap: wrap; gap: 12px 20px; color: var(--ink-11); }
.chips li { display: flex; align-items: center; gap: 8px; }
</style>
