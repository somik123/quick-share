import { createRouter, createWebHistory } from 'vue-router'
import HomeView from './views/HomeView.vue'

const TopicView = () => import('./views/TopicView.vue')
const AdminLayout = () => import('./views/admin/AdminLayout.vue')

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/',
      component: HomeView,
      // old links: /?inbox=<name>
      beforeEnter: (to) => (typeof to.query.inbox === 'string' && to.query.inbox ? `/t/${to.query.inbox.toLowerCase()}` : true),
    },
    { path: '/t/:name', component: TopicView, props: true },
    {
      path: '/admin',
      component: AdminLayout,
      children: [
        { path: '', component: () => import('./views/admin/AdminOverview.vue') },
        { path: 'topics', component: () => import('./views/admin/AdminTopics.vue') },
        { path: 'topics/:name', component: () => import('./views/admin/AdminTopic.vue'), props: true },
        { path: 'files', component: () => import('./views/admin/AdminFiles.vue') },
        { path: 'blocks', component: () => import('./views/admin/AdminBlocks.vue') },
        { path: 'activity', component: () => import('./views/admin/AdminActivity.vue') },
        { path: 'logs', component: () => import('./views/admin/AdminLogs.vue') },
        { path: 'settings', component: () => import('./views/admin/AdminSettings.vue') },
        { path: 'account', component: () => import('./views/admin/AdminAccount.vue') },
      ],
    },
    // old links: /<box name>
    { path: '/:name([a-zA-Z0-9_-]{1,64})', redirect: (to) => `/t/${String(to.params.name).toLowerCase()}` },
    { path: '/:rest(.*)*', redirect: '/' },
  ],
})
