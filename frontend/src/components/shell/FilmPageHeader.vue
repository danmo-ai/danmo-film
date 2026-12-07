<script setup lang="ts">
defineProps<{
  eyebrow: string;
  title: string;
  lead?: string;
}>();
</script>

<template>
  <header class="film-page-header">
    <div class="film-page-header__copy">
      <p class="film-page-header__eyebrow">{{ eyebrow }}</p>
      <h1>{{ title }}</h1>
      <p v-if="lead" class="film-page-header__lead">{{ lead }}</p>
    </div>
    <div v-if="$slots.actions" class="film-page-header__actions">
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.film-page-header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 20px;
  padding: 32px 4px 20px;
  box-sizing: border-box;
}

.film-page-header__copy { min-width: 0; }

.film-page-header__eyebrow {
  margin: 0 0 8px;
  color: var(--film-accent);
  font-size: var(--film-text-2xs);
  font-weight: 600;
  letter-spacing: .16em;
  line-height: 1.3;
  text-transform: uppercase;
}

.film-page-header h1 {
  margin: 0 0 8px;
  color: var(--dq-label-primary);
  font-family: var(--dq-font-serif, var(--dq-font-sans));
  font-size: clamp(28px, 3.5vw, 40px);
  font-weight: 600;
  line-height: 1.1;
  letter-spacing: -.035em;
}

.film-page-header__lead {
  margin: 0;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-sm);
  line-height: 1.5;
}

.film-page-header__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  flex: none;
}

@media (max-width: 720px) {
  .film-page-header { flex-direction: column; align-items: flex-start; padding: 24px 4px 16px; }
}
</style>
