import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import { fileURLToPath, URL } from 'node:url'

export default defineConfig({
  base: './',
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/onlinePreview': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
    },
  },
  build: {
    outDir: '../internal/api/dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 1500,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return
          if (id.includes('pdfjs-dist')) return 'chunk-pdf'
          if (id.includes('docx-preview') || id.includes('jszip')) return 'chunk-docx'
          if (id.includes('@vue-office/excel') || id.includes('exceljs')) return 'chunk-excel'
          if (id.includes('monaco-editor')) return 'chunk-monaco'
          if (id.includes('shiki')) return 'chunk-shiki'
          if (id.includes('online-3d-viewer') || id.includes('three')) return 'chunk-3d'
          if (id.includes('@mlightcad')) return 'chunk-cad'
          if (id.includes('simple-mind-map')) return 'chunk-mindmap'
          if (id.includes('bpmn-js') || id.includes('diagram-js')) return 'chunk-bpmn'
          if (id.includes('@ofdrw')) return 'chunk-ofd'
          if (id.includes('artplayer') || id.includes('hls.js') || id.includes('mpegts.js')) return 'chunk-media'
          if (id.includes('heic-to') || id.includes('ag-psd') || id.includes('utif2') || id.includes('viewerjs')) return 'chunk-image'
          if (id.includes('postal-mime') || id.includes('msgreader') || id.includes('foliate-js')) return 'chunk-doc'
          if (id.includes('vue') || id.includes('lucide-vue-next')) return 'chunk-vue'
        },
      },
    },
  },
})
