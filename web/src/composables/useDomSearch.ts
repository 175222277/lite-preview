import { onBeforeUnmount, ref, watch, type Ref } from 'vue'
import type { SearchOptions, SearchStatus } from '@/types/search'
import { applyDomSearchHighlight, type DomHighlightHandle } from '@/utils/domHighlight'

export function useDomSearch(params: {
  containerRef: Ref<HTMLElement | null>
  scrollHostRef: Ref<HTMLElement | null>
  ready: Ref<boolean>
  getSearchOptions: () => SearchOptions | undefined
  emitStatus: (status: SearchStatus) => void
}) {
  const activeIdx = ref(-1)
  let handle: DomHighlightHandle | null = null
  let lastQuerySignature = ''

  function emitCurrentStatus() {
    const total = handle?.total || 0
    params.emitStatus({
      supported: true,
      total,
      currentIndex: total > 0 && activeIdx.value >= 0 ? activeIdx.value + 1 : 0,
    })
  }

  function clearSearch() {
    handle?.clear()
    handle = null
    activeIdx.value = -1
    lastQuerySignature = ''
    emitCurrentStatus()
  }

  function runSearch(forceJump = false) {
    if (!params.ready.value || !params.containerRef.value) {
      clearSearch()
      return
    }
    const opts = params.getSearchOptions()
    if (!opts || !opts.query) {
      clearSearch()
      return
    }

    const sig = JSON.stringify([opts.query, opts.caseSensitive, opts.matchDiacritics, opts.wholeWord])
    const queryChanged = sig !== lastQuerySignature

    if (queryChanged || !handle) {
      lastQuerySignature = sig
      handle = applyDomSearchHighlight(params.containerRef.value, opts, params.scrollHostRef.value)
      if (handle.total > 0) {
        activeIdx.value = 0
        handle.updateActive(0, opts.highlightAll)
        handle.scrollToMatch(0)
      } else {
        activeIdx.value = -1
      }
    } else {
      const idx = activeIdx.value >= 0 ? activeIdx.value : 0
      handle.updateActive(idx, opts.highlightAll)
      if (forceJump && handle.total > 0) {
        handle.scrollToMatch(idx)
      }
    }
    emitCurrentStatus()
  }

  function jumpTo(zeroBasedIndex: number) {
    if (!handle || handle.total === 0) return
    const total = handle.total
    const next = ((zeroBasedIndex % total) + total) % total
    activeIdx.value = next
    const opts = params.getSearchOptions()
    handle.updateActive(next, opts?.highlightAll ?? true)
    handle.scrollToMatch(next)
    emitCurrentStatus()
  }

  function searchNext() {
    if (!handle || handle.total === 0) return
    jumpTo(activeIdx.value + 1)
  }

  function searchPrev() {
    if (!handle || handle.total === 0) return
    jumpTo(activeIdx.value - 1)
  }

  watch(
    () => {
      const opts = params.getSearchOptions()
      return [
        params.ready.value,
        opts?.query,
        opts?.highlightAll,
        opts?.caseSensitive,
        opts?.matchDiacritics,
        opts?.wholeWord,
      ]
    },
    () => {
      runSearch(false)
    }
  )

  onBeforeUnmount(() => {
    clearSearch()
  })

  return {
    runSearch,
    clearSearch,
    searchNext,
    searchPrev,
  }
}
