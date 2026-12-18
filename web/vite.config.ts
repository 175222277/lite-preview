import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, URL } from 'node:url'

const PDFJS_ASSET_DIRS = ['cmaps', 'standard_fonts', 'wasm', 'iccs'] as const

const PDFJS_MIME_TYPES: Record<string, string> = {
  '.wasm': 'application/wasm',
  '.js': 'application/javascript; charset=utf-8',
  '.mjs': 'application/javascript; charset=utf-8',
  '.bcmap': 'application/octet-stream',
  '.pfb': 'application/octet-stream',
  '.ttf': 'font/ttf',
  '.icc': 'application/vnd.iccprofile',
}

function pdfjsAssetsPlugin(): Plugin {
  const pkgRoot = fileURLToPath(new URL('./node_modules/pdfjs-dist', import.meta.url))

  return {
    name: 'pdfjs-assets',
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const reqPath = (req.url || '').split('?')[0]
        const match = reqPath.match(/^\/pdfjs\/(cmaps|standard_fonts|wasm|iccs)\/([^/]+)$/)
        if (!match) return next()

        const [, dir, file] = match
        const dirRoot = path.resolve(pkgRoot, dir)
        const target = path.resolve(dirRoot, decodeURIComponent(file))
        if (!target.startsWith(dirRoot + path.sep) || !fs.existsSync(target)) {
          return next()
        }

        const ext = path.extname(target).toLowerCase()
        res.setHeader('Content-Type', PDFJS_MIME_TYPES[ext] || 'application/octet-stream')
        fs.createReadStream(target).pipe(res)
      })
    },
    generateBundle() {
      for (const dir of PDFJS_ASSET_DIRS) {
        const dirPath = path.join(pkgRoot, dir)
        if (!fs.existsSync(dirPath)) continue
        for (const entry of fs.readdirSync(dirPath, { withFileTypes: true })) {
          if (!entry.isFile()) continue
          this.emitFile({
            type: 'asset',
            fileName: `pdfjs/${dir}/${entry.name}`,
            source: fs.readFileSync(path.join(dirPath, entry.name)),
          })
        }
      }
    },
  }
}

export default defineConfig({
  base: './',
  plugins: [vue(), tailwindcss(), pdfjsAssetsPlugin()],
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
