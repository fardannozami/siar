<script setup lang="ts">
import { ref, watch } from 'vue'
import { pending, type Ask } from '../confirm'

const el = ref<HTMLDialogElement>()
const shown = ref<Ask | null>(null) // isi tetap ada selama animasi menutup
watch(() => pending.ask, (a) => { if (a) { shown.value = a; el.value!.showModal() } }, { flush: 'post' })
function close(ok: boolean) {
  pending.done(ok)
  pending.ask = null
  if (el.value!.open) el.value!.close()
}
</script>

<template>
  <dialog ref="el" class="overlay" aria-labelledby="ask-title" @close="pending.ask && close(false)" @click.self="close(false)">
    <div v-if="shown" class="body">
      <h2 id="ask-title">{{ shown.title }}</h2>
      <p class="muted">{{ shown.text }}</p>
      <div class="foot">
        <button class="btn" autofocus @click="close(false)">Batal</button>
        <button class="btn" :class="shown.danger ? 'destroy' : 'primary'" @click="close(true)">{{ shown.action }}</button>
      </div>
    </div>
  </dialog>
</template>

<style scoped>
dialog { width: min(460px, calc(100vw - 32px)); padding: 0; border: 0; border-radius: var(--r-card); background: var(--surface); color: inherit; box-shadow: var(--shadow-modal); opacity: 0; translate: 0 16px; transition: opacity .2s var(--ease), translate .2s var(--ease), overlay .2s allow-discrete, display .2s allow-discrete; }
dialog::backdrop { background: var(--backdrop); opacity: 0; transition: opacity .2s var(--ease), overlay .2s allow-discrete, display .2s allow-discrete; }
dialog[open], dialog[open]::backdrop { opacity: 1; translate: 0; }
@starting-style { dialog[open] { opacity: 0; translate: 0 16px; } dialog[open]::backdrop { opacity: 0; } }
.body { display: grid; gap: 4px; padding: 20px; }
.foot { display: flex; justify-content: flex-end; gap: 8px; margin-top: 20px; }
@media (prefers-color-scheme: dark) { dialog { background: var(--ink-2); } }
@media (max-width: 767px) {
  dialog { width: 100%; max-width: none; margin: auto 0 0; border-radius: 14px 14px 0 0; opacity: 1; translate: 0 100%; transition-duration: .3s; }
  @starting-style { dialog[open] { opacity: 1; translate: 0 100%; } }
  .body { padding-bottom: max(24px, calc(12px + env(safe-area-inset-bottom))); }
  h2 { font-size: 20px; line-height: 28px; }
  .foot { flex-direction: column-reverse; }
}
@media (prefers-reduced-motion: reduce) { dialog { translate: 0; } }
</style>
