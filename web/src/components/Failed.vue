<script setup lang="ts">
defineProps<{ text: string }>()
defineEmits<{ retry: [] }>()
</script>

<template>
  <div class="empty" role="alert"><strong>Data gagal dimuat</strong><span>{{ text }}</span><button class="btn" @click="$emit('retry')">Coba lagi</button></div>
</template>

<style scoped>.btn { margin-top: 12px; }</style>
