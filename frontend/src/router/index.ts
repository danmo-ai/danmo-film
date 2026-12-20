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
        name: 'long_video_home',
        component: () => import('@/views/LongVideoWorkspaceHome.vue'),
      },
      {
        path: 'series/:seriesId',
        name: 'long_video_series',
        component: () => import('@/views/LongVideoSeriesView.vue'),
      },
      {
        path: 'novel/:seriesId',
        name: 'long_video_novel_adaptation',
        component: () => import('@/views/LongVideoNovelAdaptationView.vue'),
      },
      {
        path: 'episode/:episodeId',
        name: 'long_video_create',
        component: () => import('@/views/LongVideoCreateView.vue'),
      },
    ],
  },
  {
    path: '/worlds',
    name: 'previz_worlds',
    component: () => import('@/views/PrevizWorldsView.vue'),
  },
  {
    path: '/model-logs',
    name: 'model_logs',
    component: () => import('@/views/ModelLogsView.vue'),
  },
  {
    path: '/task-logs',
    name: 'task_logs',
    component: () => import('@/views/TaskLogsView.vue'),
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
