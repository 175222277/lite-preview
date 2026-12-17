import { defineAsyncComponent, type Component } from 'vue'
import type { PreviewMode } from '@/api/client'

export const rendererRegistry: Record<PreviewMode, () => Promise<Component>> = {
  pdf: () => import('@/components/renderers/PdfViewer.vue'),
  docx: () => import('@/components/renderers/DocxViewer.vue'),
  office_pdf: () => import('@/components/renderers/PdfViewer.vue'),
  excel: () => import('@/components/renderers/ExcelViewer.vue'),
  image: () => import('@/components/renderers/ImageViewer.vue'),
  tiff: () => import('@/components/renderers/SpecialImageViewer.vue'),
  psd: () => import('@/components/renderers/SpecialImageViewer.vue'),
  heic: () => import('@/components/renderers/SpecialImageViewer.vue'),
  svg: () => import('@/components/renderers/SandboxFrameViewer.vue'),
  html: () => import('@/components/renderers/HtmlViewer.vue'),
  code: () => import('@/components/renderers/CodeViewer.vue'),
  markdown: () => import('@/components/renderers/MarkdownViewer.vue'),
  archive: () => import('@/components/renderers/ArchiveViewer.vue'),
  media: () => import('@/components/renderers/MediaViewer.vue'),
  ofd: () => import('@/components/renderers/OfdViewer.vue'),
  email: () => import('@/components/renderers/EmailViewer.vue'),
  epub: () => import('@/components/renderers/EpubViewer.vue'),
  '3d': () => import('@/components/renderers/Model3dViewer.vue'),
  cad: () => import('@/components/renderers/CadViewer.vue'),
  mindmap: () => import('@/components/renderers/MindMapViewer.vue'),
  bpmn: () => import('@/components/renderers/BpmnViewer.vue'),
  unsupported: () => import('@/components/renderers/UnsupportedView.vue'),
}

export function resolveRenderer(mode: PreviewMode) {
  return defineAsyncComponent({
    loader: rendererRegistry[mode] || rendererRegistry.unsupported,
    delay: 150,
  })
}
