<script setup lang="ts">
withDefaults(defineProps<{ name: keyof typeof paths; size?: number }>(), { size: 16 })
</script>

<script lang="ts">
const paths = {
  calendar: 'M8 3v3M16 3v3M4 10h16M6 5h12a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z',
  queue: 'M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01',
  channels: 'M9.5 14.5l5-5M11 7l1.5-1.5a4.2 4.2 0 0 1 6 6L17 13M13 17l-1.5 1.5a4.2 4.2 0 0 1-6-6L7 11',
  write: 'M4 20h4L19 9l-4-4L4 16zM13 7l4 4',
  image: 'M6 4h12a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM4 16l4.5-4.5 8 8M14 13l2-2 4 4M14.5 8h.01',
  user: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM5 20c.6-3.5 3.4-5 7-5s6.4 1.5 7 5',
  sun: 'M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM12 3v1.5M12 19.5V21M3 12h1.5M19.5 12H21M5.6 5.6l1.1 1.1M17.3 17.3l1.1 1.1M5.6 18.4l1.1-1.1M17.3 6.7l1.1-1.1',
  moon: 'M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5z',
  reply: 'M20 12a8 8 0 0 1-11.700 7.100L4 20l1-4A8 8 0 1 1 20 12zM8.500 10.500h7M8.500 13.500h4.500',
  assistant: 'M11 4l1.7 4.8a2 2 0 0 0 1.2 1.2L18.700 11.700l-4.800 1.700a2 2 0 0 0-1.200 1.200L11 19.400l-1.700-4.800a2 2 0 0 0-1.200-1.200L3.300 11.700 8.100 10a2 2 0 0 0 1.200-1.200zM19 3.500v4M17 5.500h4',
  check: 'M6 12.5l4 4 8-9',
  down: 'M6 9.5l6 6 6-6',
  prev: 'M14.5 6l-6 6 6 6',
  next: 'M9.5 6l6 6-6 6',
  plus: 'M12 5v14M5 12h14',
  close: 'M6 6l12 12M18 6L6 18',
}
</script>

<template>
  <svg viewBox="0 0 24 24" :width="size" :height="size" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="paths[name]" vector-effect="non-scaling-stroke" /></svg>
</template>

<style scoped>svg { flex: none; }</style>
