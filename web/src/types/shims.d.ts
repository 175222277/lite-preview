/// <reference types="vite/client" />

declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<Record<string, any>, Record<string, any>, any>
  export default component
}

declare module 'utif2' {
  export function decode(buf: ArrayBuffer): any[]
  export function decodeImage(buf: ArrayBuffer, ifd: any): void
  export function toRGBA8(ifd: any): Uint8Array
}

declare module 'online-3d-viewer' {
  export class EmbeddedViewer {
    constructor(parentDiv: HTMLElement, parameters?: Record<string, any>)
    LoadModelFromUrlList(urls: string[]): void
    Destroy(): void
  }
  export class RGBColor {
    constructor(r: number, g: number, b: number)
  }
}

declare module 'simple-mind-map' {
  export default class MindMap {
    constructor(options: Record<string, any>)
    setData(data: any): void
    view: { fit: () => void; enlarge: () => void; narrow: () => void }
    destroy(): void
  }
}

declare module 'simple-mind-map/src/parse/xmind.js' {
  const xmind: {
    parseXmindFile(file: Blob | File): Promise<any>
  }
  export default xmind
}

declare module 'foliate-js/view.js' {}

declare module '@vue-office/excel' {
  import type { DefineComponent } from 'vue'
  const VueOfficeExcel: DefineComponent<any, any, any>
  export default VueOfficeExcel
}

declare module '@vue-office/excel/lib/index.css' {}
