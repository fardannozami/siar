<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, countPending, pending, session } from './api'
import ConfirmDialog from './components/ConfirmDialog.vue'
import Icon from './components/Icon.vue'
import ThemeButton from './components/ThemeButton.vue'

const route = useRoute()
const router = useRouter()
const panel = ref<HTMLElement>()
const menu = ref<HTMLElement>()
watch(() => session.user, (u) => { if (!u && session.loaded) router.push('/login') })
watch(() => route.path, () => { panel.value?.scrollTo(0, 0); window.scrollTo(0, 0) }, { flush: 'post' })

watch(() => session.user?.id, countPending, { immediate: true })
const timer = window.setInterval(() => { if (!document.hidden) countPending() }, 60000)
onUnmounted(() => clearInterval(timer))

const writing = computed(() => route.path === '/compose' || route.path.endsWith('/edit'))
const inner = computed(() => writing.value || /^\/(posts|replies)\/./.test(route.path))
const back = () => (window.history.state?.back ? router.back() : router.push('/'))
const initial = computed(() => session.user?.name.trim().charAt(0).toUpperCase())

async function logout() {
  await api('POST', '/auth/logout').catch(() => {})
  session.user = null
}
</script>

<template>
  <div v-if="session.user" class="shell" :class="{ writing }">
    <header class="bar">
      <button v-if="inner" class="back" @click="back"><Icon name="prev" :size="20" />Kembali</button>
      <RouterLink v-else to="/" class="brand"><img src="/icon.svg" alt="" width="24" height="24" />Siar</RouterLink>
      <ThemeButton class="tema" />
      <button class="avatar" popovertarget="akun" :aria-label="pending.count ? `Akun, ${pending.count} draf balasan menunggu persetujuan` : 'Akun'">{{ initial }}<span v-if="pending.count" class="dot" /></button>
    </header>
    <div id="akun" ref="menu" popover class="overlay">
      <p>{{ session.user.name }}<br /><span class="muted">{{ session.user.email }}</span></p>
      <RouterLink to="/replies" class="btn" @click="menu?.hidePopover()"><Icon name="reply" />Balas otomatis<span v-if="pending.count" class="count num" :aria-label="`${pending.count} draf menunggu persetujuan`">{{ pending.count }}</span></RouterLink>
      <RouterLink to="/assistant" class="btn" @click="menu?.hidePopover()"><Icon name="assistant" />Asisten AI</RouterLink>
      <RouterLink to="/account" class="btn" @click="menu?.hidePopover()"><Icon name="user" />Akun</RouterLink>
      <button class="btn" @click="logout">Keluar</button>
    </div>

    <nav class="nav" aria-label="Utama">
      <div class="top wide"><RouterLink to="/" class="brand"><img src="/icon.svg" alt="" width="24" height="24" />Siar</RouterLink><ThemeButton /></div>
      <RouterLink to="/compose" class="btn write" :class="{ primary: !writing }"><Icon name="write" />Tulis post</RouterLink>
      <RouterLink to="/" class="item"><Icon name="calendar" />Jadwal</RouterLink>
      <RouterLink to="/queue" class="item"><Icon name="queue" />Antrean</RouterLink>
      <RouterLink to="/channels" class="item"><Icon name="channels" />Kanal</RouterLink>
      <RouterLink to="/replies" class="item wide"><Icon name="reply" />Balas otomatis<span v-if="pending.count" class="count num" :aria-label="`${pending.count} draf menunggu persetujuan`">{{ pending.count }}</span></RouterLink>
      <RouterLink to="/assistant" class="item wide"><Icon name="assistant" />Asisten AI</RouterLink>
      <RouterLink to="/account" class="item wide"><Icon name="user" />Akun</RouterLink>
      <div class="me wide"><span>{{ session.user.name }}</span><button class="btn pill" @click="logout">Keluar</button></div>
    </nav>
    <main ref="panel"><RouterView :key="$route.path" /></main>
    <ConfirmDialog />
  </div>
  <RouterView v-else />
</template>

<style scoped>
.brand { display: inline-flex; align-items: center; gap: 8px; font-size: 16px; line-height: 24px; text-decoration: none; }
.brand img { border-radius: 6px; }
.count { min-width: 18px; padding: 0 5px; border-radius: 99px; background: var(--red-3); color: var(--red-11); font-size: 11px; line-height: 18px; text-align: center; }
.item .count { margin-left: auto; }
.dot { position: absolute; top: -1px; right: -1px; width: 10px; height: 10px; border-radius: 99px; background: var(--red-9); box-shadow: 0 0 0 2px var(--surface); }

@media (min-width: 768px) {
  .shell { display: grid; grid-template-columns: 232px minmax(0, 1fr); height: 100dvh; }
  .bar { display: none; }
  .nav { display: flex; flex-direction: column; gap: 1px; padding: 18px 12px; }
  .top { display: flex; align-items: center; justify-content: space-between; padding: 0 4px 0 8px; }
  .write { margin: 20px 0 16px; }
  .item { display: flex; align-items: center; gap: 8px; height: 36px; padding: 0 10px; border-radius: var(--r); color: var(--ink-11); text-decoration: none; transition: background-color .15s var(--ease), color .15s var(--ease); }
  .item:hover { background: var(--ink-3); color: var(--ink-12); }
  .item.router-link-exact-active { background: var(--ink-4); color: var(--ink-12); }
  .me { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: auto; padding-left: 10px; }
  .me span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  main { margin: 8px 8px 8px 0; padding: 32px var(--gutter) 64px; border-radius: var(--r-card); background: var(--surface); box-shadow: var(--shadow-panel); overflow: auto; overscroll-behavior: none; scrollbar-width: thin; }
}
@media (min-width: 768px) {
  :where([data-theme='dark']) .item:hover { background: var(--ink-1); }
  :where([data-theme='dark']) .item.router-link-exact-active { background: var(--ink-2); }
}
@media (max-width: 767px) {
  .wide, .item.wide { display: none; }
  .bar { position: sticky; z-index: 5; top: 0; display: flex; align-items: center; justify-content: space-between; height: calc(56px + env(safe-area-inset-top)); padding: env(safe-area-inset-top) var(--gutter) 0; background: var(--surface); box-shadow: 0 .5px 0 var(--line); }
  .back { display: flex; align-items: center; gap: 4px; height: 44px; margin-left: -6px; padding: 0 8px 0 0; border: 0; background: none; cursor: pointer; }
  .tema { margin: 0 12px 0 auto; }
  .avatar { position: relative; width: 32px; height: 32px; padding: 0; border: 0; border-radius: 99px; background: var(--ink-3); color: var(--ink-11); cursor: pointer; transition: scale .15s var(--ease); }
  .avatar:active { scale: .94; }
  .avatar::after { content: ''; position: absolute; inset: -6px; }
  #akun { position: fixed; inset: calc(60px + env(safe-area-inset-top)) 12px auto auto; width: 260px; margin: 0; padding: 16px; border: 0; border-radius: var(--r-card); background: var(--surface); color: inherit; box-shadow: var(--shadow-menu); overflow-wrap: anywhere; }
  #akun .btn { width: 100%; margin-top: 16px; }
  #akun .btn + .btn { margin-top: 8px; }
  .nav { position: fixed; z-index: 5; inset: auto 0 0; display: grid; grid-template-columns: repeat(3, 1fr) auto; align-items: center; gap: 4px; height: var(--tabbar); padding: 0 12px env(safe-area-inset-bottom) 8px; background: var(--surface); box-shadow: 0 -.5px 0 var(--line); }
  .item { display: grid; justify-items: center; gap: 2px; padding: 8px 0; color: var(--ink-10); font-size: 12px; line-height: 16px; text-decoration: none; transition: scale .15s var(--ease); }
  .item:active { scale: .97; }
  .item svg { width: 22px; height: 22px; }
  .item.router-link-exact-active { color: var(--ink-12); }
  .write { order: 1; }
  .writing .nav { display: none; }
  main { min-height: calc(100dvh - 56px); padding: 20px var(--gutter) calc(var(--tabbar) + 32px); background: var(--surface); }
}
@media (max-width: 767px) { :where([data-theme='dark']) :is(.bar, .nav) { background: var(--ground); } :where([data-theme='dark']) #akun { background: var(--ink-2); } }
</style>
