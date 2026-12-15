<script setup lang="ts">
import { computed } from 'vue'
import { OFDViewer } from '@ofdrw/ofdrw-viewer-ui/vue'
import '@ofdrw/ofdrw-viewer-ui/style.css'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const source = computed(() => getRawFileUrl(props.meta.id))
</script>

<template>
  <div class="h-full w-full bg-slate-100 overflow-hidden">
    <OFDViewer :source="source" class="h-full w-full" />
  </div>
</template>
