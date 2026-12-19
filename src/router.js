import { createRouter, createWebHistory } from 'vue-router'
import OverviewPage from './views/OverviewPage.vue'
import AccountsPage from './views/AccountsPage.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/settings', alias: '/auth/callback', name: 'settings', component: () => import('./views/SettingsPage.vue') },
    { path: '/planning', name: 'planning', component: () => import('./views/PlanningPage.vue') },
    { path: '/review', redirect: { name: 'transactions', query: { view: 'review' } } },
    { path: '/insights', name: 'insights', component: () => import('./views/InsightsPage.vue') },
    { path: '/activity', name: 'activity', component: () => import('./views/ActivityPage.vue') },
    { path: '/', name: 'overview', component: OverviewPage },
    { path: '/accounts', name: 'accounts', component: AccountsPage },
    { path: '/cards', name: 'cards', component: () => import('./views/CardsPage.vue') },
    { path: '/subscriptions', name: 'subscriptions', component: () => import('./views/SubscriptionsPage.vue') },
    { path: '/transactions', name: 'transactions', component: () => import('./views/TransactionsPage.vue') },
  ],
  scrollBehavior: () => ({ top: 0 }),
})
