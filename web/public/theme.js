// Dimuat sebelum halaman digambar supaya tema tidak berkedip.
// Tanpa pilihan tersimpan, tema mengikuti perangkat.
(() => {
  const root = document.documentElement
  const device = matchMedia('(prefers-color-scheme: dark)')
  const system = () => (device.matches ? 'dark' : 'light')
  const saved = () => { try { return localStorage.getItem('theme') } catch { return null } }
  function apply(theme) {
    root.classList.add('switching')
    root.dataset.theme = theme
    document.querySelector('meta[name=theme-color]').content = theme === 'dark' ? '#080807' : '#ffffff'
    requestAnimationFrame(() => requestAnimationFrame(() => root.classList.remove('switching')))
  }
  const sync = () => apply(saved() || system())
  window.toggleTheme = () => {
    const next = root.dataset.theme === 'dark' ? 'light' : 'dark'
    try { next === system() ? localStorage.removeItem('theme') : localStorage.setItem('theme', next) } catch { /* penyimpanan diblokir */ }
    apply(next)
  }
  device.addEventListener('change', sync)
  addEventListener('storage', sync)
  sync()
})()
