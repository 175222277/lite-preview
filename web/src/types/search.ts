export interface SearchOptions {
  query: string
  highlightAll: boolean
  caseSensitive: boolean
  matchDiacritics: boolean
  wholeWord: boolean
}

export interface SearchStatus {
  supported: boolean
  unsupportedHint?: string
  canSwitchToPdf?: boolean
  total: number
  currentIndex: number
  indexing?: boolean
  indexedPages?: number
  totalPages?: number
  isScannedPdf?: boolean
  ocrAvailable?: boolean
  ocrStatus?: 'idle' | 'running' | 'done' | 'error' | 'unavailable'
  ocrCompletedPages?: number
  ocrTotalPages?: number
  ocrError?: string
}

export interface SearchController {
  next: () => void
  prev: () => void
  jumpTo: (index: number) => void
  triggerOcr?: () => void
}

export function createDefaultSearchOptions(initial?: Partial<SearchOptions>): SearchOptions {
  return {
    query: initial?.query ?? '',
    highlightAll: initial?.highlightAll ?? true,
    caseSensitive: initial?.caseSensitive ?? false,
    matchDiacritics: initial?.matchDiacritics ?? false,
    wholeWord: initial?.wholeWord ?? false,
  }
}

export function createDefaultSearchStatus(): SearchStatus {
  return {
    supported: true,
    total: 0,
    currentIndex: 0,
  }
}
