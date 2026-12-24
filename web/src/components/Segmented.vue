<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'

const props = defineProps<{ options: { id: string; label: string; count?: number }[]; label: string }>()
const picked = defineModel<string>({ required: true })
const track = ref<HTMLElement>()
const pill = ref({ x: 0, w: 0 })
const ready = ref(false) // penempatan pertama tanpa animasi

function place() {
  const el = track.value?.querySelector<HTMLElement>('[aria-checked="true"]')
  if (el) pill.value = { x: el.offsetLeft, w: el.offsetWidth }
}
watch(picked, () => { ready.value = true; place() }, { flush: 'post' })
let ro: ResizeObserver
onMounted(() => { ro = new ResizeObserver(place); for (const b of track.value!.querySelectorAll('button')) ro.observe(b) })
onUnmounted(() => ro.disconnect())

function step(by: number) {
  const i = props.options.findIndex((o) => o.id === picked.value)
  picked.value = props.options.at((i + by) % props.options.length)!.id
  track.value!.querySelectorAll('button')[props.options.findIndex((o) => o.id === picked.value)]!.focus()
}
</script>

<template>
  <div ref="track" class="track" role="radiogroup" :aria-label="label" @keydown.right.prevent="step(1)" @keydown.left.prevent="step(-1)">
    <span class="thumb" :class="{ ready }" :style="{ width: `${pill.w}px`, transform: `translateX(${pill.x}px)` }" />
    <button v-for="o in options" :key="o.id" type="button" role="radio" :aria-checked="o.id === picked" :tabindex="o.id === picked ? 0 : -1" @click="picked = o.id">
      {{ o.label }}<span v-if="o.count" class="count num">{{ o.count }}</span>
    </button>
  </div>
</template>

<style scoped>
.track { position: relative; display: inline-flex; gap: 4px; max-width: 100%; padding: 4px; border-radius: 99px; background: var(--ink-3); overflow: hidden; }
:where([data-theme='dark']) .track { background: var(--ink-2); }
.thumb { position: absolute; left: 0; top: 4px; bottom: 4px; border-radius: 99px; background: var(--control); box-shadow: var(--shadow-button); }
.thumb.ready { transition: transform .3s var(--ease), width .3s var(--ease); }
button { position: relative; display: flex; align-items: center; justify-content: center; gap: 6px; height: 28px; padding: 0 11px; border: 0; border-radius: 99px; background: none; color: var(--ink-11); white-space: nowrap; cursor: pointer; transition: color .15s var(--ease); }
button[aria-checked='true'] { color: var(--ink-12); }
button:focus-visible { outline-offset: -2px; }
.count { min-width: 18px; padding: 0 5px; border-radius: 99px; background: var(--red-3); color: var(--red-11); font-size: 11px; line-height: 18px; text-align: center; }
@media (hover: hover) { button:hover { color: var(--ink-12); } }
@media (max-width: 767px) { .track { display: flex; } button { flex: 1 1 auto; height: 34px; padding: 0 8px; font-size: 14px; } .count { font-size: 12px; } }
</style>
