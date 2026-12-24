import { createApp } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import App from './App.vue'
import { followUpdates } from './version'
import { api, session, type User } from './api'
import '@fontsource-variable/inter/wght.css'
import './styles.css'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: () => import('./views/Calendar.vue') },
    { path: '/queue', component: () => import('./views/Queue.vue') },
    { path: '/channels', component: () => import('./views/Channels.vue') },
    { path: '/replies', component: () => import('./views/Replies.vue') },
    { path: '/replies/new', component: () => import('./views/ReplyForm.vue') },
    { path: '/replies/persona', component: () => import('./views/Persona.vue') },
    { path: '/replies/:id', component: () => import('./views/ReplyForm.vue') },
    { path: '/assistant', component: () => import('./views/Assistant.vue') },
    { path: '/account', component: () => import('./views/Account.vue') },
    { path: '/compose', component: () => import('./views/Composer.vue') },
    { path: '/posts/:id/edit', component: () => import('./views/Composer.vue') },
    { path: '/posts/:id', component: () => import('./views/PostDetail.vue') },
    { path: '/login', component: () => import('./views/Login.vue'), meta: { public: true } },
    { path: '/:rest(.*)', redirect: '/' },
  ],
})

router.beforeEach(async (to) => {
  if (!session.loaded) {
    session.user = await api<User>('GET', '/me').catch(() => null)
    session.loaded = true
  }
  if (!to.meta.public && !session.user) return '/login'
  if (to.path === '/login' && session.user) return '/'
})

followUpdates(router)
createApp(App).use(router).mount('#app')
