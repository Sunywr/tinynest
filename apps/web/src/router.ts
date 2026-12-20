import { createRouter, createWebHistory } from 'vue-router'
import LandingView from './views/LandingView.vue'

/** Vue Router 4 with normal (hash-free) history mode. Protected routes are
 *  guarded by App.vue against the session state so the public landing page can
 *  always render without a redirect loop. */
export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'landing', component: LandingView, meta: { public: true } },
    { path: '/login', name: 'login', component: LandingView, meta: { public: true } },
    { path: '/onboarding', name: 'onboarding', component: () => import('./views/OnboardingView.vue') },
    { path: '/bills', name: 'bills', component: () => import('./views/BillsView.vue'), meta: { nav: '账单' } },
    { path: '/budgets', name: 'budgets', component: () => import('./views/BudgetsView.vue'), meta: { nav: '预算' } },
    { path: '/charts', name: 'charts', component: () => import('./views/ChartsView.vue'), meta: { nav: '图表' } },
    { path: '/charts/spending', name: 'spending', component: () => import('./views/SpendingStructureView.vue'), meta: { nav: '消费结构' } },
    { path: '/assets', name: 'assets', component: () => import('./views/AssetsView.vue'), meta: { nav: '资产' } },
    { path: '/work/hourly', name: 'hourly', component: () => import('./views/WorkView.vue'), meta: { nav: '时薪计算器' } },
    { path: '/work/hourly/settings', name: 'work-settings', component: () => import('./views/WorkSettings.vue'), meta: { nav: '工作设置' } },
    { path: '/me', name: 'me', component: () => import('./views/MeView.vue'), meta: { nav: '我的' } },
    { path: '/me/settings', name: 'settings', component: () => import('./views/SettingsView.vue'), meta: { nav: '设置' } },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

export const APP_ROUTES = new Set(['landing', 'login'])
