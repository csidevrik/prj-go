import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// El panel lo sirve "hogar panel servir" (Go). En desarrollo (npm run dev)
// las llamadas /api, /serie y /musica van a ese servidor.
const go = 'http://127.0.0.1:8770'
export default defineConfig({
  plugins: [react()],
  server: { proxy: { '/api': go, '/serie': go, '/musica': go } },
  build: { outDir: 'dist', emptyOutDir: true },
})
