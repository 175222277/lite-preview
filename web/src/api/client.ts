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
    return { enableUploadUi: true, maxUploadSizeMb: 300, enableDwgPlugin: false }
  }
  return res.json()
}

export interface UploadProgress {
  percent: number
  loaded: number
  total: number
}

export async function uploadFile(
  file: File,
  opts?: {
    watermark?: string
    apiKey?: string
    onProgress?: (progress: UploadProgress) => void
  }
): Promise<FileMeta> {
  const form = new FormData()
  if (opts?.watermark) {
    form.append('watermark', opts.watermark)
  }
  form.append('file', file)

  return new Promise<FileMeta>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', apiUrl('/api/v1/upload'))
    if (opts?.apiKey) {
      xhr.setRequestHeader('X-API-Key', opts.apiKey)
    }

    if (opts?.onProgress) {
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable && ev.total > 0) {
          opts.onProgress?.({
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
