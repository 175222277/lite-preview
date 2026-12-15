<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Artplayer from 'artplayer'
import Hls from 'hls.js'
import mpegts from 'mpegts.js'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const containerRef = ref<HTMLDivElement | null>(null)
let art: Artplayer | null = null
let hlsInst: Hls | null = null
let flvInst: mpegts.Player | null = null

const isAudio = computed(() => {
  const ext = props.meta.filename.toLowerCase().split('.').pop() || ''
  return ['mp3', 'wav', 'ogg'].includes(ext) || props.meta.mime.startsWith('audio/')
})

const mediaUrl = computed(() => getRawFileUrl(props.meta.id))

function cleanup() {
  hlsInst?.destroy()
  hlsInst = null
  flvInst?.destroy()
  flvInst = null
  art?.destroy(false)
  art = null
}

function initPlayer() {
  cleanup()
  if (isAudio.value || !containerRef.value) return

  const ext = props.meta.filename.toLowerCase().split('.').pop() || ''
  art = new Artplayer({
    container: containerRef.value,
    url: mediaUrl.value,
    type: ext,
    fullscreen: true,
    fullscreenWeb: true,
    pip: true,
    playbackRate: true,
    setting: true,
    customType: {
      m3u8(video: HTMLMediaElement, url: string) {
        if (Hls.isSupported()) {
          hlsInst?.destroy()
          hlsInst = new Hls()
          hlsInst.loadSource(url)
          hlsInst.attachMedia(video)
        } else if (video.canPlayType('application/vnd.apple.mpegurl')) {
          video.src = url
        }
      },
      flv(video: HTMLMediaElement, url: string) {
        if (mpegts.isSupported()) {
          flvInst?.destroy()
          flvInst = mpegts.createPlayer({ type: 'flv', url })
          flvInst.attachMediaElement(video)
          flvInst.load()
        }
      },
      ts(video: HTMLMediaElement, url: string) {
        if (mpegts.isSupported()) {
          flvInst?.destroy()
          flvInst = mpegts.createPlayer({ type: 'mpegts', url })
          flvInst.attachMediaElement(video)
          flvInst.load()
        }
      },
    },
  })
}

onMounted(initPlayer)
watch(() => props.meta.id, initPlayer)
onBeforeUnmount(cleanup)
</script>

<template>
  <div class="h-full w-full bg-slate-950 flex items-center justify-center p-6">
    <div v-if="isAudio" class="w-full max-w-lg rounded-2xl bg-slate-900 border border-slate-800 p-6 text-center">
      <p class="text-sm font-medium text-slate-100 mb-4 truncate">{{ meta.filename }}</p>
      <audio :src="mediaUrl" controls class="w-full" />
    </div>
    <div v-else ref="containerRef" class="w-full h-full max-w-5xl max-h-[82vh]" />
  </div>
</template>
