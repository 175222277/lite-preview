<script setup lang="ts">
import { defineAsyncComponent, onMounted, ref, watch } from 'vue'
import { extractArchiveEntry, fetchArchiveTree, type ArchiveNode, type FileMeta } from '@/api/client'
import ArchiveTreeNode from './ArchiveTreeNode.vue'

// Lazy import PreviewPage to avoid circular static dependency when previewing nested archives
const EmbeddedPreviewPage = defineAsyncComponent(() => import('@/views/PreviewPage.vue'))

const props = defineProps<{
  meta: FileMeta
}>()

const tree = ref<ArchiveNode[]>([])
const loadingTree = ref(true)
const treeError = ref('')
const selectedPath = ref('')
const extracting = ref(false)
const extractError = ref('')
const activeChildId = ref('')

async function loadTree() {
  loadingTree.value = true
  treeError.value = ''
  selectedPath.value = ''
  activeChildId.value = ''
  try {
    tree.value = await fetchArchiveTree(props.meta.id)
  } catch (err: any) {
    treeError.value = err?.message || '读取压缩包目录失败'
  } finally {
    loadingTree.value = false
  }
}

async function onSelectNode(node: ArchiveNode) {
  if (node.isDir) return
  selectedPath.value = node.path
  extracting.value = true
  extractError.value = ''
  try {
    const childMeta = await extractArchiveEntry(props.meta.id, node.path)
    activeChildId.value = childMeta.id
  } catch (err: any) {
    extractError.value = err?.message || '抽取文件失败'
    activeChildId.value = ''
  } finally {
    extracting.value = false
  }
}

onMounted(loadTree)
watch(() => props.meta.id, loadTree)
</script>

<template>
  <div class="h-full flex bg-white overflow-hidden">
    <aside class="w-72 shrink-0 border-r border-slate-200 flex flex-col bg-slate-50">
      <div class="px-3 py-2.5 border-b border-slate-200 text-xs font-semibold text-slate-700">
        压缩包目录（零落盘虚拟流）
      </div>
      <div class="flex-1 overflow-auto p-2 space-y-0.5">
        <div v-if="loadingTree" class="p-4 text-xs text-slate-500">正在解析目录树...</div>
        <div v-else-if="treeError" class="p-4 text-xs text-red-600">{{ treeError }}</div>
        <div v-else-if="!tree.length" class="p-4 text-xs text-slate-500">压缩包为空</div>
        <ArchiveTreeNode
          v-else
          v-for="node in tree"
          :key="node.path"
          :node="node"
          :selected-path="selectedPath"
          @select="onSelectNode"
        />
      </div>
    </aside>

    <section class="flex-1 min-w-0 h-full relative bg-slate-100">
      <div v-if="extracting" class="h-full flex items-center justify-center text-sm text-slate-500">
        正在按需抽取 {{ selectedPath }}...
      </div>
      <div v-else-if="extractError" class="h-full flex items-center justify-center p-6 text-sm text-red-600">
        {{ extractError }}
      </div>
      <div v-else-if="!activeChildId" class="h-full flex items-center justify-center text-sm text-slate-500">
        请从左侧选择一个文件进行预览
      </div>
      <EmbeddedPreviewPage v-else :id="activeChildId" :embedded="true" />
    </section>
  </div>
</template>
