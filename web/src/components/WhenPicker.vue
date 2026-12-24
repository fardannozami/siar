<script setup lang="ts">
// Pemilih waktu: input bawaan tetap dipakai, tetapi labelnya selalu berformat Indonesia.
import { computed } from 'vue'
import { dayKey, shortDay, toLocalInput } from '../api'
const at = defineModel<string>({ required: true })

const date = computed({ get: () => at.value.slice(0, 10), set: (v) => { if (v) at.value = `${v}T${clock.value}` } })
const clock = computed({ get: () => at.value.slice(11, 16), set: (v) => { if (v) at.value = `${date.value}T${v}` } })
const today = dayKey(new Date())

const quick = computed(() => {
  const n = new Date(), day = (add: number, h: number) => new Date(n.getFullYear(), n.getMonth(), n.getDate() + add, h)
  const monday = ((8 - n.getDay()) % 7) || 7
  return [
    { label: 'Nanti 19.00', d: day(0, 19) }, { label: 'Besok 09.00', d: day(1, 9) },
    { label: 'Besok 19.00', d: day(1, 19) }, { label: 'Senin 09.00', d: day(monday, 9) },
  ].filter((q, i) => q.d > n && !(i === 3 && monday === 1)).slice(0, 3)
})
function open(e: Event) {
  try { (e.currentTarget as HTMLInputElement).showPicker() } catch { /* peramban lama: input tetap bisa diketik */ }
}
</script>

<template>
  <fieldset>
    <legend>Waktu terbit</legend>
    <div class="pair">
      <label class="pick"><span>{{ shortDay(new Date(at)) }}</span><input v-model.lazy="date" type="date" :min="today" aria-label="Tanggal terbit" @click="open" /></label>
      <label class="pick clock num"><span>{{ clock.replace(':', '.') }}</span><input v-model.lazy="clock" type="time" aria-label="Jam terbit" @click="open" /></label>
    </div>
    <div class="quick">
      <button v-for="q in quick" :key="q.label" type="button" class="btn pill num" :aria-pressed="toLocalInput(q.d) === at" @click="at = toLocalInput(q.d)">{{ q.label }}</button>
    </div>
  </fieldset>
</template>

<style scoped>
legend { padding: 0 0 8px; }
.pair { display: grid; grid-template-columns: minmax(0, 1fr) 88px; gap: 8px; }
.pick { position: relative; display: flex; align-items: center; height: var(--h); padding: 0 12px; border-radius: var(--r); background: var(--ink-3); font: 500 var(--field) var(--sans); white-space: nowrap; transition: background-color .15s var(--ease); }
.pick input { position: absolute; inset: 0; width: 100%; height: 100%; margin: 0; padding: 0; border: 0; opacity: 0; cursor: pointer; font-size: 16px; }
.pick:focus-within { background: var(--ink-4); box-shadow: 0 0 0 2px var(--ink-10); }
.clock { justify-content: center; }
.quick { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin-top: 12px; }
.quick .btn { padding: 0; font-size: 12px; }
@media (max-width: 767px) { .quick .btn { font-size: 14px; } }
.quick [aria-pressed='true'] { background: var(--ink-3); box-shadow: 0 0 0 1px var(--ink-8); }
:where([data-theme='dark']) .quick [aria-pressed='true'] { background: var(--ink-5); box-shadow: 0 0 0 .5px var(--ink-9); }
</style>
