<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as OV from 'online-3d-viewer'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const containerRef = ref<HTMLDivElement | null>(null)
const errorMsg = ref('')
let viewer: OV.EmbeddedViewer | null = null

function init3D() {
  errorMsg.value = ''
  viewer?.Destroy()
  viewer = null
  if (!containerRef.value) return

  try {
    viewer = new OV.EmbeddedViewer(containerRef.value, {
      backgroundColor: new OV.RGBColor(241, 245, 249),
      defaultColor: new OV.RGBColor(148, 163, 184),
    })
    // Pass filename hint in hash/query so online-3d-viewer identifies the format extension cleanly
    const url = `${getRawFileUrl(props.meta.id)}#${encodeURIComponent(props.meta.filename)}`
    viewer.LoadModelFromUrlList([url])
  } catch (err: any) {
    errorMsg.value = err?.message || '3D 模型加载失败'
  }
}

onMounted(init3D)
watch(() => props.meta.id, init3D)
onBeforeUnmount(() => {
  viewer?.Destroy()
})
</script>

<template>
  <div class="h-full w-full relative bg-slate-100">
    <div v-if="errorMsg" class="absolute inset-0 flex items-center justify-center text-sm text-red-600 z-10">
      {{ errorMsg }}
    </div>
    <div ref="containerRef" class="w-full h-full" />
  </div>
</template>
