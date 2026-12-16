export type PreviewMode =
  | 'pdf'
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
    return { enableUploadUi: true, maxUploadSizeMb: 50, enableDwgPlugin: false }
  }
  return res.json()
}

export async function uploadFile(
  file: File,
  opts?: { watermark?: string; apiKey?: string }
): Promise<FileMeta> {
  const form = new FormData()
  if (opts?.watermark) {
    form.append('watermark', opts.watermark)
  }
  form.append('file', file)

  const headers: Record<string, string> = {}
  if (opts?.apiKey) {
    headers['X-API-Key'] = opts.apiKey
  }

  const res = await fetch(apiUrl('/api/v1/upload'), {
    method: 'POST',
    headers,
    body: form,
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `上传失败 (HTTP ${res.status})`)
  }
  return data as FileMeta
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
