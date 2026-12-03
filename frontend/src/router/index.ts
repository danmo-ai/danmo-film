import { createRouter, createWebHashHistory } from 'vue-router';
import type { RouteRecordRaw } from 'vue-router';

const routes: RouteRecordRaw[] = [
  { path: '/', redirect: '/workspace' },
  {
    path: '/workspace',
    component: () => import('@/views/LongVideoWorkspaceLayout.vue'),
    children: [
      {
        path: '',
        name: 'long_video_projects',
        component: () => import('@/views/LongVideoWorkspaceHome.vue'),
      },
      {
        path: 'project/:seriesId',
        name: 'long_video_series',
        component: () => import('@/views/LongVideoSeriesView.vue'),
      },
      {
        path: 'novel/:seriesId',
        name: 'long_video_novel_adaptation',
        component: () => import('@/views/LongVideoNovelAdaptationView.vue'),
      },
      {
        path: 'episode/:projectId',
        name: 'long_video_create',
        component: () => import('@/views/LongVideoCreateView.vue'),
      },
    ],
  },
  {
    path: '/model-logs',
    name: 'model_logs',
    component: () => import('@/views/ModelLogsView.vue'),
  },
  {
    path: '/settings',
    name: 'settings',
    component: () => import('@/views/SettingsView.vue'),
  },
];

const router = createRouter({
  history: createWebHashHistory(),
  routes,
});

export default router;
