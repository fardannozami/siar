import type { Router } from 'vue-router'

// Tab yang dibiarkan terbuka memuat ulang dirinya setelah Siar diperbarui,
// kecuali saat pengguna sedang menulis post.
export function followUpdates(router: Router) {
  if (!import.meta.env.PROD) return
  let stale = false
  async function check() {
    if (stale) return
    // '/' bisa berupa beranda publik, yang tidak memuat aplikasi.
    const html = await fetch('/login', { cache: 'no-store' }).then((r) => (r.ok ? r.text() : '')).catch(() => '')
    const latest = html.match(/\/assets\/index-[\w-]+\.js/)?.[0]
    stale = !!latest && !document.querySelector(`script[src="${latest}"]`)
  }
  const writing = () => /^\/compose$|\/edit$|^\/replies\/./.test(router.currentRoute.value.path)

  document.addEventListener('visibilitychange', async () => {
    if (document.visibilityState !== 'visible') return
    await check()
    if (stale && !writing()) location.reload()
  })
  router.beforeEach((to, from) => {
    if (!from.matched.length) return
    if (stale) { location.assign(to.fullPath); return false }
    void check()
  })
  // Potongan halaman versi lama sudah tidak ada di server.
  router.onError(async (_, to) => {
    await check()
    if (stale) location.assign(to.fullPath)
  })
}
