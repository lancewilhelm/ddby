import { writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath, URL } from 'node:url'
import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

const apiPort = process.env.PORT || loadEnv('development', process.cwd(), 'PORT').PORT || '3001'

function keepDistPlaceholder() {
  return {
    name: 'keep-dist-gitkeep',
    closeBundle() {
      writeFileSync(resolve('dist/.gitkeep'), '')
    },
  }
}

export default defineConfig({
  plugins: [vue(), tailwindcss(), keepDistPlaceholder()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    proxy: {
      '/api': {
        target: `http://127.0.0.1:${apiPort}`,
      },
      '/mcp': {
        target: `http://127.0.0.1:${apiPort}`,
      },
    },
  },
})
