<template>
  <div class="main-container film-shell dq-app-shell">
    <header class="film-topbar app-header">
      <FilmSideNav :active-page="activePage" @navigate="onNavigate" />
    </header>
    <main class="film-main app-main dq-app-main">
      <router-view />
    </main>
    <FilmTaskQueueDrawer />
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import FilmSideNav from '@/components/shell/FilmSideNav.vue';
import FilmTaskQueueDrawer from '@/components/shell/FilmTaskQueueDrawer.vue';

const route = useRoute();
const router = useRouter();

const CREATE_SECTION = new Set([
  'long_video_projects',
  'long_video_series',
  'long_video_create',
]);

function navActiveForRoute(name: unknown): string {
  const n = String(name || 'long_video_projects');
  if (CREATE_SECTION.has(n)) return 'long_video_create';
  return n;
}

const activePage = ref(navActiveForRoute(route.name));

watch(
  () => route.name,
  (name) => {
    activePage.value = navActiveForRoute(name);
  },
);

function onNavigate(name: string) {
  if (name === 'long_video_create') {
    void router.push({ name: 'long_video_projects' });
    return;
  }
  void router.push({ name });
}
</script>

<style scoped>
.main-container {
  height: 100%;
}
</style>
