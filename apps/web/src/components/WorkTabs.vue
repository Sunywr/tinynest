<script setup lang="ts">
defineProps<{ month?: string }>()
</script>

<template>
  <header>
    <h2>工作</h2>
    <nav v-sliding-highlight="'.segmented-btn'" class="segmented work-tabs" aria-label="工作页签">
      <router-link class="segmented-btn" exact-active-class="active" :to="{ name: 'hourly', query: { month } }">
        时薪计算器
      </router-link>
      <router-link class="segmented-btn" exact-active-class="active" :to="{ name: 'work-settings', query: { month } }">
        工作设置
      </router-link>
    </nav>
  </header>
</template>

<style scoped>
.work-tabs .segmented-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: var(--touch-min);
  text-decoration: none;
}
@media (max-width: 480px) {
  .work-tabs { width: 100%; }
  .work-tabs .segmented-btn { flex: 1; padding-inline: 6px; }
}
</style>
