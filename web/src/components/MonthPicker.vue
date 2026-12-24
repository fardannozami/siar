<script setup lang="ts">
// Kalender ringkas untuk HP: titik di bawah tanggal menandai post.
import { dayKey, postStatus, type Post } from '../api'

defineProps<{ days: Date[]; month: Date; byDay: Map<string, Post[]>; today: string }>()
const picked = defineModel<string>({ required: true })
const label = (d: Date, n: number) => d.toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'long' }) + (n ? `, ${n} post` : '')
</script>

<template>
  <div class="month">
    <span v-for="n in ['Sen', 'Sel', 'Rab', 'Kam', 'Jum', 'Sab', 'Min']" :key="n" class="dow">{{ n }}</span>
    <template v-for="d in days" :key="dayKey(d)">
      <span v-if="d.getMonth() !== month.getMonth()" />
      <button v-else :class="{ today: dayKey(d) === today }" :aria-pressed="picked === dayKey(d)" :aria-label="label(d, byDay.get(dayKey(d))?.length ?? 0)" @click="picked = dayKey(d)">
        <span class="n num">{{ d.getDate() }}</span>
        <span class="dots"><i v-for="p in byDay.get(dayKey(d))?.slice(0, 3)" :key="p.id" :class="postStatus(p)" /></span>
      </button>
    </template>
  </div>
</template>

<style scoped>
.month { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); }
.dow { padding-bottom: 4px; color: var(--ink-10); font-size: 13px; line-height: 20px; text-align: center; }
button { display: grid; justify-items: center; align-content: center; gap: 3px; height: 46px; padding: 0; border: 0; background: none; cursor: pointer; }
.n { display: grid; place-items: center; width: 32px; height: 32px; border-radius: 99px; transition: scale .15s var(--ease), background-color .15s var(--ease); }
button:active .n { scale: .92; background: var(--ink-3); }
.today .n { background: var(--ink-3); }
[aria-pressed='true'] .n, [aria-pressed='true']:active .n { background: var(--ink-12); color: var(--ink-1); }
.dots { display: flex; gap: 3px; height: 5px; }
i { width: 5px; height: 5px; border-radius: 99px; background: var(--ink-9); }
.published { background: var(--green-9); }
.failed { background: var(--red-9); }
.uncertain { background: var(--amber-9); }
.publishing { background: var(--blue-9); }
.draft { background: none; box-shadow: inset 0 0 0 1px var(--ink-9); }
</style>
