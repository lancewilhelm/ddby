import { createRouter, createWebHistory } from 'vue-router'
import OverviewPage from './views/OverviewPage.vue'
import TransactionsPage from './views/TransactionsPage.vue'
import AccountsPage from './views/AccountsPage.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'overview', component: OverviewPage },
    { path: '/accounts', name: 'accounts', component: AccountsPage },
    { path: '/transactions', name: 'transactions', component: TransactionsPage },
  ],
  scrollBehavior: () => ({ top: 0 }),
})
