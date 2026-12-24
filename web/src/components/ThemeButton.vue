<script setup lang="ts">
import Icon from './Icon.vue'
const toggle = () => (window as unknown as { toggleTheme(): void }).toggleTheme() // public/theme.js
</script>

<template>
  <button type="button" class="theme" aria-label="Ganti mode terang atau gelap" title="Ganti mode terang atau gelap" @click="toggle">
    <Icon name="moon" :size="20" class="moon" /><Icon name="sun" :size="20" class="sun" />
  </button>
</template>

<style scoped>
.theme { position: relative; display: grid; place-items: center; width: 32px; height: 32px; padding: 0; border: 0; border-radius: 99px; background: none; color: var(--ink-11); cursor: pointer; transition: scale .15s var(--ease), background-color .15s var(--ease); }
.theme::after { content: ''; position: absolute; inset: -6px; }
.theme:active { scale: .94; }
.sun { display: none; }
[data-theme='dark'] .sun { display: block; }
[data-theme='dark'] .moon { display: none; }
@media (hover: hover) { .theme:hover { background: var(--ink-4); color: var(--ink-12); } }
</style>
