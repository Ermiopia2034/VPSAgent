import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// The Go binary serves this bundle from /v2/, beside the htmx dashboard at /.
export default defineConfig({
  base: '/v2/',
  plugins: [react()],
  build: { outDir: 'dist', emptyOutDir: true },
})
