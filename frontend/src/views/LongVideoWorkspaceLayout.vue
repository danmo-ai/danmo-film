<template>
  <div class="lv-workspace">
    <div class="lv-workspace__main">
      <router-view />
    </div>
  </div>
</template>

<script setup lang="ts">
import { provide } from 'vue';
import '@/styles/long-video.css';

provide('lvRefreshWorkspaceNav', () => undefined);
</script>

<style scoped>
.lv-workspace {
  display: flex;
  height: 100%;
  min-height: 0;
  width: 100%;
  overflow: hidden;
}

.lv-workspace__main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
</style>
