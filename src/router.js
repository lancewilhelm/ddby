import { createRouter, createWebHistory } from 'vue-router'
import OverviewPage from './views/OverviewPage.vue'
import TransactionsPage from './views/TransactionsPage.vue'
import AccountsPage from './views/AccountsPage.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/settings', alias: '/auth/callback', name: 'settings', component: () => import('./views/SettingsPage.vue') },
    { path: '/planning', name: 'planning', component: () => import('./views/PlanningPage.vue') },
    { path: '/review', name: 'review', component: () => import('./views/ReviewPage.vue') },
    { path: '/insights', name: 'insights', component: () => import('./views/InsightsPage.vue') },
    { path: '/activity', name: 'activity', component: () => import('./views/ActivityPage.vue') },
    { path: '/', name: 'overview', component: OverviewPage },
    { path: '/accounts', name: 'accounts', component: AccountsPage },
    { path: '/transactions', name: 'transactions', component: TransactionsPage },
  ],
  scrollBehavior: () => ({ top: 0 }),
})
