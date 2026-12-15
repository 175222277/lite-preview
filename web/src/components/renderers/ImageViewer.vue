<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Viewer from 'viewerjs'
import 'viewerjs/dist/viewer.css'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const imgRef = ref<HTMLImageElement | null>(null)
let viewer: Viewer | null = null
const src = computed(() => getRawFileUrl(props.meta.id))

function initViewer() {
  viewer?.destroy()
  if (imgRef.value) {
    viewer = new Viewer(imgRef.value, {
      inline: true,
      navbar: false,
      title: false,
      toolbar: {
        zoomIn: 1,
        zoomOut: 1,
        oneToOne: 1,
        reset: 1,
        rotateLeft: 1,
        rotateRight: 1,
        flipHorizontal: 1,
        flipVertical: 1,
      },
    })
  }
}

onMounted(initViewer)
watch(src, () => {
  viewer?.update()
})
onBeforeUnmount(() => {
  viewer?.destroy()
})
</script>

<template>
  <div class="h-full w-full bg-slate-900 flex items-center justify-center overflow-hidden">
    <img ref="imgRef" :src="src" :alt="meta.filename" class="hidden" />
  </div>
</template>
