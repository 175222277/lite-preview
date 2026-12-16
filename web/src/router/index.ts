import { createRouter, createWebHistory } from 'vue-router'

declare global {
  interface Window {
    __CTX_PATH__?: string
  }
}

const basePath = (typeof window !== 'undefined' ? window.__CTX_PATH__ : '') || '/'

const router = createRouter({
  history: createWebHistory(basePath),
  routes: [
    {
      path: '/',
      name: 'home',
      component: () => import('@/views/HomeUpload.vue'),
    },
    {
      path: '/view/:id',
      name: 'preview',
      component: () => import('@/views/PreviewPage.vue'),
      props: true,
    },
    {
      path: '/:pathMatch(.*)*',
      redirect: '/',
    },
  ],
})

export default router
