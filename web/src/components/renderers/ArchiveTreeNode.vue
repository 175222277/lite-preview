<script setup lang="ts">
import { ref } from 'vue'
import { Folder, FolderOpen, File } from 'lucide-vue-next'
import { formatBytes, type ArchiveNode } from '@/api/client'

const props = defineProps<{
  node: ArchiveNode
  selectedPath: string
  depth?: number
}>()

const emit = defineEmits<{
  (e: 'select', node: ArchiveNode): void
}>()

const expanded = ref((props.depth ?? 0) < 1)

function onClick() {
  if (props.node.isDir) {
    expanded.value = !expanded.value
  } else {
    emit('select', props.node)
  }
}
</script>

<template>
  <div>
    <button
      type="button"
      class="w-full flex items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-xs transition-colors cursor-pointer"
      :class="selectedPath === node.path ? 'bg-slate-900 text-white' : 'text-slate-700 hover:bg-slate-100'"
      :style="{ paddingLeft: `${(depth ?? 0) * 14 + 8}px` }"
      @click="onClick"
    >
      <FolderOpen v-if="node.isDir && expanded" class="w-3.5 h-3.5 shrink-0 opacity-75" />
      <Folder v-else-if="node.isDir" class="w-3.5 h-3.5 shrink-0 opacity-75" />
      <File v-else class="w-3.5 h-3.5 shrink-0 opacity-75" />
      <span class="truncate flex-1" :title="node.path">{{ node.name }}</span>
      <span v-if="!node.isDir" class="text-[11px] opacity-60 shrink-0">{{ formatBytes(node.size) }}</span>
    </button>

    <div v-if="node.isDir && expanded && node.children?.length">
      <ArchiveTreeNode
        v-for="child in node.children"
        :key="child.path"
        :node="child"
        :selected-path="selectedPath"
        :depth="(depth ?? 0) + 1"
        @select="(n) => emit('select', n)"
      />
    </div>
  </div>
</template>
