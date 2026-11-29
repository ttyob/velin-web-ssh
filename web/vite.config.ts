import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/ws': { target: 'ws://127.0.0.1:8080', ws: true },
    },
  },
  build: {
    target: 'esnext',
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    cssCodeSplit: true,
    rollupOptions: {
      output: {
        // Keep core libraries in independently cacheable chunks. These names
        // receive a content hash from Vite and can use immutable HTTP caching.
        manualChunks: {
          'vue-vendor': ['vue', 'vue-router', 'pinia'],
          'editor-vendor': ['codemirror', '@codemirror/view', '@codemirror/state', '@codemirror/language', '@codemirror/search', '@codemirror/commands', '@codemirror/lint', '@codemirror/merge'],
        },
      },
    },
  },
})
