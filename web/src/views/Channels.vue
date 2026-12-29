<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Avatar from '../components/Avatar.vue'
import Icon from '../components/Icon.vue'
import PlatformBadge from '../components/PlatformBadge.vue'
import Skeleton from '../components/Skeleton.vue'
import { api, message, type Channel, type Provider } from '../api'
import { ask } from '../confirm'

const route = useRoute()
const router = useRouter()
const providers = ref<Provider[]>([])
const channels = ref<Channel[]>([])
const error = ref((route.query.error as string) ?? '')
const loading = ref(true)

async function load() {
  try { [providers.value, channels.value] = await Promise.all([api<Provider[]>('GET', '/providers'), api<Channel[]>('GET', '/channels')]) }
  catch (e) { error.value = message(e) } finally { loading.value = false }
}
onMounted(() => {
  // Izin balasan otomatis diminta dari halaman lain; kembalikan pengguna ke sana.
  const from = sessionStorage.getItem('oauth-from')
  sessionStorage.removeItem('oauth-from')
  if (from && route.query.connected) router.replace(from)
  else load()
})

async function disconnect(c: Channel) {
  if (!(await ask({ title: `Putuskan ${c.name}?`, text: 'Post terjadwal ke kanal ini tidak akan terbit.', action: 'Putuskan', danger: true }))) return
  try {
    const res = await api<{ revoke_failed: boolean }>('DELETE', `/channels/${c.id}`)
    error.value = res.revoke_failed ? `${c.name} sudah diputus, tetapi izin Siar di platformnya gagal dicabut. Cabut lewat pengaturan akun di platform itu.` : ''
    await load()
  } catch (e) { error.value = message(e) }
}
const ready = computed(() => providers.value.filter((p) => p.configured))
const linked = (p: Provider) => channels.value.some((c) => c.provider === p.id)
const fresh = computed(() => ready.value.filter((p) => !linked(p)))
const more = computed(() => ready.value.filter(linked)) // satu platform boleh punya beberapa akun
const inactive = computed(() => providers.value.filter((p) => !p.configured))
const connectURL = (id: string, c?: Channel) => `/api/oauth/${id}/start?${[c?.replies === 'ready' && 'replies=1', c?.metrics === 'ready' && 'metrics=1'].filter(Boolean).join('&')}`
</script>

<template>
  <div class="col page">
    <header class="head"><h1>Kanal</h1></header>
    <p v-if="error" class="notice" role="alert">{{ error }}</p>
    <Skeleton v-if="loading" :rows="3" />
    <template v-else>
      <section>
        <div v-if="channels.length" class="card rows">
          <div v-for="c in channels" :key="c.id" class="line" :class="{ broken: c.status === 'needs_reconnect' }">
            <Avatar :channel="c" />
            <div class="who"><p>{{ c.name }}</p>
              <p v-if="c.status === 'needs_reconnect'" class="error small">Izin berakhir. Hubungkan ulang agar post bisa terbit.</p>
              <p v-else-if="c.username" class="muted small">@{{ c.username }}</p></div>
            <a v-if="c.status === 'needs_reconnect'" class="btn pill" :href="connectURL(c.provider, c)">Hubungkan ulang</a>
            <button class="btn pill danger" :aria-label="`Putuskan ${c.name}`" @click="disconnect(c)">Putuskan</button>
          </div>
        </div>
        <div v-else class="empty"><Icon name="channels" :size="24" /><strong>Belum ada akun terhubung</strong><span>Hubungkan satu akun untuk mulai menjadwalkan.</span></div>
      </section>
      <section v-if="fresh.length">
        <h2>Tambah akun</h2>
        <div class="card rows">
          <div v-for="p in fresh" :key="p.id" class="line"><PlatformBadge :id="p.id" /><p class="who">{{ p.name }}</p><a class="btn pill" :href="connectURL(p.id)" :aria-label="`Hubungkan ${p.name}`">Hubungkan</a></div>
        </div>
      </section>
      <details v-if="more.length" class="card">
        <summary><Icon name="plus" /><span class="who">Tambah akun lain</span><Icon name="down" class="chev" /></summary>
        <p class="muted small note">Siar menghubungkan akun yang sedang masuk di browser ini. Ganti akun di platformnya dulu sebelum menambah.</p>
        <div v-for="p in more" :key="p.id" class="line"><PlatformBadge :id="p.id" /><p class="who">{{ p.name }}</p><a class="btn pill" :href="connectURL(p.id)" :aria-label="`Tambah akun ${p.name}`">Tambah</a></div>
      </details>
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
section + section, details + section { margin-top: 32px; }
details { margin-top: 12px; }
summary { display: flex; align-items: center; gap: 12px; min-height: 48px; padding: 0 16px; border-radius: inherit; list-style: none; cursor: pointer; }
summary::-webkit-details-marker { display: none; }
summary:focus-visible { outline-offset: -2px; }
summary svg { color: var(--ink-10); }
summary .who { flex-basis: 0; }
.chev { transition: rotate .2s var(--ease); }
[open] > summary .chev { rotate: 180deg; }
.note { padding: 0 16px 12px; }
details .line { border-top: .5px solid var(--line); }
h2 { margin-bottom: 12px; }
.line { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; min-height: 60px; padding: 12px 12px 12px 16px; }
.who { flex: 1 1 120px; min-width: 0; overflow-wrap: anywhere; }
@media (max-width: 767px) { .broken .who { flex-basis: calc(100% - 48px); } .broken .btn { flex: 1; } }
.hint { margin: -8px 0 12px; }
.chips { display: flex; flex-wrap: wrap; gap: 12px 20px; color: var(--ink-11); }
.chips li { display: flex; align-items: center; gap: 8px; }
</style>
