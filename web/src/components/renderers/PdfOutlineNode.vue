<script setup lang="ts">
import { ref } from 'vue'
import { ChevronRight, ChevronDown } from 'lucide-vue-next'

export interface PdfOutlineEntry {
  id: string
  title: string
  dest: string | unknown[] | null
  pageNumber: number | null
  children: PdfOutlineEntry[]
}

const props = withDefaults(
  defineProps<{
    node: PdfOutlineEntry
    depth?: number
    activePage: number
  }>(),
  { depth: 0 }
)

const emit = defineEmits<{
  (e: 'select', node: PdfOutlineEntry): void
}>()

const expanded = ref(props.depth < 1)

function toggleExpand() {
  expanded.value = !expanded.value
}
</script>

<template>
  <div>
    <div
      class="group flex items-center gap-1 rounded-md px-1.5 py-1 text-xs transition-colors"
      :class="
        node.pageNumber != null && node.pageNumber === activePage
          ? 'bg-slate-900 text-white font-medium'
          : 'text-slate-700 hover:bg-slate-100'
      "
      :style="{ paddingLeft: `${depth * 14 + 6}px` }"
    >
      <button
        v-if="node.children.length > 0"
        type="button"
        class="shrink-0 p-0.5 rounded hover:bg-black/10 cursor-pointer"
        :aria-expanded="expanded"
        :aria-label="expanded ? '折叠章节' : '展开章节'"
        @click.stop="toggleExpand"
      >
        <ChevronDown v-if="expanded" class="w-3.5 h-3.5" />
        <ChevronRight v-else class="w-3.5 h-3.5" />
      </button>
      <span v-else class="w-4 shrink-0" />

      <button
        type="button"
        class="flex-1 min-w-0 flex items-center justify-between gap-2 text-left cursor-pointer"
        :aria-current="node.pageNumber != null && node.pageNumber === activePage ? 'page' : undefined"
        :title="node.title"
        @click="emit('select', node)"
      >
        <span class="truncate leading-5">{{ node.title }}</span>
        <span
          v-if="node.pageNumber != null"
          class="shrink-0 text-[11px] tabular-nums"
          :class="
            node.pageNumber === activePage
              ? 'text-slate-300'
              : 'text-slate-400 group-hover:text-slate-500'
          "
        >
          {{ node.pageNumber }}
        </span>
      </button>
    </div>

    <div v-if="expanded && node.children.length > 0" class="mt-0.5 space-y-0.5">
      <PdfOutlineNode
        v-for="child in node.children"
        :key="child.id"
        :node="child"
        :depth="depth + 1"
        :active-page="activePage"
        @select="(n) => emit('select', n)"
      />
    </div>
  </div>
</template>
