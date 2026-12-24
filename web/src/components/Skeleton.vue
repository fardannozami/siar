<script setup lang="ts">
withDefaults(defineProps<{ rows?: number }>(), { rows: 4 })
</script>

<template>
  <div class="card rows" role="status" aria-label="Memuat">
    <div v-for="n in rows" :key="n" class="r"><i class="a" /><i class="b" :style="{ width: `${70 - (n % 3) * 14}%` }" /></div>
  </div>
</template>

<style scoped>
.r { display: flex; align-items: center; gap: 12px; height: 60px; padding: 0 16px; }
i { height: 12px; border-radius: 99px; background: var(--ink-4); animation: pulse 1.2s ease-in-out infinite alternate; }
.a { width: 40px; }
@keyframes pulse { to { opacity: .45; } }
</style>
