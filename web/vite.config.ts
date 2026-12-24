import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// changeOrigin sengaja mati: server memeriksa Origin terhadap Host.
export default defineConfig({
  plugins: [vue()],
  build: { assetsInlineLimit: 0 }, // CSP melarang font data:
  server: { proxy: { '/api': 'http://localhost:8080', '/privacy': 'http://localhost:8080', '/terms': 'http://localhost:8080' } },
})
