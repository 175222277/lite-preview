import { computeFileSha256 } from '@/utils/sha256'

export type PreviewMode =
  | 'pdf'
  | 'docx'
  | 'office_pdf'
  | 'excel'
  | 'image'
  | 'tiff'
  | 'psd'
  | 'heic'
  | 'svg'
  | 'html'
  | 'code'
  | 'markdown'
  | 'archive'
  | 'media'
  | 'ofd'
  | 'email'
  | 'epub'
  | '3d'
  | 'cad'
  | 'mindmap'
  | 'bpmn'
  | 'unsupported'

export interface FileMeta {
  id: string
  sha256?: string
  filename: string
  size: number
  mime: string
  mode: PreviewMode
  canConvertPdf: boolean
  watermark?: string
  highlight?: string
  status?: string
  previewUrl?: string
}

export interface ArchiveNode {
  name: string
  path: string
  isDir: boolean
  size: number
  ext?: string
  children?: ArchiveNode[]
}

export interface PublicConfig {
  enableUploadUi: boolean
  maxUploadSizeMb: number
  enableDwgPlugin: boolean
  ocrAvailable?: boolean
}

export interface OCRWord {
  text: string
  x: number
  y: number
  w: number
  h: number
  start: number
  end: number
}

export interface OCRPageResult {
  pageNum: number
  width: number
  height: number
  text: string
  words: OCRWord[]
}

export interface OCRJobStatus {
  available: boolean
  status: 'idle' | 'running' | 'done' | 'error' | 'unavailable'
  totalPages: number
  completedPages: number
  error?: string
  pages?: OCRPageResult[]
}

export function getCtxPath(): string {
  if (typeof window === 'undefined') return ''
  return (window.__CTX_PATH__ || '').replace(/\/+$/, '')
}

export function apiUrl(path: string): string {
  return `${getCtxPath()}${path}`
}

export function getRawFileUrl(id: string, download = false): string {
  return apiUrl(`/api/v1/file/${encodeURIComponent(id)}/raw${download ? '?download=1' : ''}`)
}

export function getPdfFileUrl(
  id: string,
  opts?: { singlePage?: boolean; password?: string; watermark?: string }
): string {
  const params = new URLSearchParams()
  if (opts?.singlePage) params.set('singlePage', 'true')
  if (opts?.password) params.set('password', opts.password)
  if (opts?.watermark) params.set('watermark', opts.watermark)
  const qs = params.toString()
  return apiUrl(`/api/v1/file/${encodeURIComponent(id)}/pdf${qs ? `?${qs}` : ''}`)
}

export async function fetchPublicConfig(): Promise<PublicConfig> {
  const res = await fetch(apiUrl('/api/v1/config'))
  if (!res.ok) {
    return { enableUploadUi: true, maxUploadSizeMb: 1024, enableDwgPlugin: false, ocrAvailable: false }
  }
  return res.json()
}

export async function fetchOcrStatus(id: string, sincePage = 0): Promise<OCRJobStatus> {
  const qs = sincePage > 0 ? `?sincePage=${sincePage}` : ''
  const res = await fetch(apiUrl(`/api/v1/file/${encodeURIComponent(id)}/ocr${qs}`))
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `获取 OCR 状态失败 (HTTP ${res.status})`)
  }
  return data as OCRJobStatus
}

export async function startOcrJob(id: string): Promise<OCRJobStatus> {
  const res = await fetch(apiUrl(`/api/v1/file/${encodeURIComponent(id)}/ocr`), {
    method: 'POST',
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `启动 OCR 识别失败 (HTTP ${res.status})`)
  }
  return data as OCRJobStatus
}

export interface UploadProgress {
  phase?: 'hashing' | 'uploading'
  percent: number
  loaded: number
  total: number
}

interface UploadCheckResponse {
  hit: boolean
  file?: FileMeta
}

class UploadCheckAbortError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'UploadCheckAbortError'
  }
}

async function checkUploadCache(
  payload: { sha256: string; size: number; filename: string; watermark?: string; highlight?: string },
  apiKey?: string
): Promise<FileMeta | null> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
  }
  if (apiKey) {
    headers['X-API-Key'] = apiKey
  }

  const res = await fetch(apiUrl('/api/v1/upload/check'), {
    method: 'POST',
    headers,
    body: JSON.stringify(payload),
  })
  const data = await res.json().catch(() => ({}))

  if (res.status === 401 || res.status === 403 || res.status === 413) {
    throw new UploadCheckAbortError(
      data.error ||
        (res.status === 413
          ? '文件体积超出服务端上传上限 (HTTP 413)'
          : `鉴权失败 (HTTP ${res.status})`)
    )
  }
  if (!res.ok) {
    return null
  }

  const checked = data as UploadCheckResponse
  return checked.hit && checked.file ? checked.file : null
}

export async function uploadFile(
  file: File,
  opts?: {
    watermark?: string
    highlight?: string
    apiKey?: string
    onProgress?: (progress: UploadProgress) => void
  }
): Promise<FileMeta> {
  // Fast path: compute local SHA-256 and check if the server already has this file cached.
  // Any non-auth/non-size failure degrades transparently to standard upload.
  try {
    const sha256 = await computeFileSha256(file, (p) => {
      opts?.onProgress?.({ phase: 'hashing', ...p })
    })
    const cached = await checkUploadCache(
      {
        sha256,
        size: file.size,
        filename: file.name,
        watermark: opts?.watermark,
        highlight: opts?.highlight,
      },
      opts?.apiKey
    )
    if (cached) {
      opts?.onProgress?.({ phase: 'uploading', percent: 100, loaded: file.size, total: file.size })
      return cached
    }
  } catch (err) {
    if (err instanceof UploadCheckAbortError) {
      throw err
    }
  }

  const form = new FormData()
  if (opts?.watermark) {
    form.append('watermark', opts.watermark)
  }
  if (opts?.highlight) {
    form.append('highlight', opts.highlight)
  }
  form.append('file', file)

  return new Promise<FileMeta>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', apiUrl('/api/v1/upload'))
    if (opts?.apiKey) {
      xhr.setRequestHeader('X-API-Key', opts.apiKey)
    }

    if (opts?.onProgress) {
      opts.onProgress({ phase: 'uploading', percent: 0, loaded: 0, total: file.size })
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable && ev.total > 0) {
          opts.onProgress?.({
            phase: 'uploading',
            percent: Math.min(100, Math.round((ev.loaded / ev.total) * 100)),
            loaded: ev.loaded,
            total: ev.total,
          })
        }
      }
    }

    xhr.onerror = () => reject(new Error('网络错误，上传中断'))
    xhr.onabort = () => reject(new Error('上传已取消'))
    xhr.onload = () => {
      let data: any = {}
      try {
        data = JSON.parse(xhr.responseText || '{}')
      } catch {}
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(data as FileMeta)
      } else if (xhr.status === 413) {
        reject(new Error(data.error || '文件体积超出服务端上传上限 (HTTP 413)'))
      } else {
        reject(new Error(data.error || `上传失败 (HTTP ${xhr.status})`))
      }
    }

    xhr.send(form)
  })
}

export async function fetchFileMeta(id: string): Promise<FileMeta> {
  const res = await fetch(apiUrl(`/api/v1/preview/${encodeURIComponent(id)}/meta`))
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `加载文件信息失败 (HTTP ${res.status})`)
  }
  return data as FileMeta
}

export async function fetchArchiveTree(id: string): Promise<ArchiveNode[]> {
  const res = await fetch(apiUrl(`/api/v1/archive/${encodeURIComponent(id)}/tree`))
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `读取压缩包目录失败 (HTTP ${res.status})`)
  }
  return (data.entries || []) as ArchiveNode[]
}

export async function extractArchiveEntry(id: string, path: string): Promise<FileMeta> {
  const res = await fetch(apiUrl(`/api/v1/archive/${encodeURIComponent(id)}/extract`), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `抽取压缩包条目失败 (HTTP ${res.status})`)
  }
  return data as FileMeta
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let idx = 0
  let v = bytes
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024
    idx++
  }
  return `${v.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}
