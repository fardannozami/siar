<script setup lang="ts">
import { ref, watch } from 'vue'
import { pending, type Ask } from '../confirm'

const el = ref<HTMLDialogElement>()
const shown = ref<Ask | null>(null) // isi tetap ada selama animasi menutup
watch(() => pending.ask, (a) => { if (a) { shown.value = a; pull.value = 0; el.value!.showModal() } }, { flush: 'post' })
function close(ok: boolean) {
  pending.done(ok)
  pending.ask = null
  if (el.value!.open) el.value!.close()
}

// Tarik panel ke bawah untuk menutup (hanya HP).
const pull = ref(0)
const dragging = ref(false)
let y0 = 0, t0 = 0, moved = false, id = -1
function down(e: PointerEvent) {
  moved = false
  if (e.button || !matchMedia('(max-width: 767px)').matches) return
  y0 = e.clientY; t0 = e.timeStamp; id = e.pointerId
}
function move(e: PointerEvent) {
  if (e.pointerId !== id) return
  const d = e.clientY - y0
  if (!dragging.value) {
    if (Math.abs(d) <= 4) return
    dragging.value = moved = true
    el.value!.setPointerCapture(id)
  }
  pull.value = d > 0 ? d : -(1 - 1 / ((-d * 0.55) / 32 + 1)) * 32
}
function up(e: PointerEvent) {
  if (e.pointerId !== id) return
  id = -1
  if (!dragging.value) return
  dragging.value = false
  const speed = (e.clientY - y0) / Math.max(1, e.timeStamp - t0)
  if (e.type === 'pointerup' && (pull.value > Math.min(64, el.value!.offsetHeight * 0.15) || speed > 0.11)) close(false)
  else pull.value = 0
}
function swallow(e: MouseEvent) { // klik di akhir tarikan bukan ketukan
  if (moved) { e.stopPropagation(); e.preventDefault(); moved = false }
}
</script>

<template>
  <dialog ref="el" class="overlay" :class="{ dragging }" :style="pull ? { '--pull': `${pull}px` } : {}" aria-labelledby="ask-title"
    @close="pending.ask && close(false)" @click.self="close(false)" @click.capture="swallow"
    @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up">
    <button class="grab" aria-label="Tutup" @click="close(false)"><span /></button>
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
dialog { width: min(460px, calc(100vw - 32px)); padding: 0; border: 0; border-radius: var(--r-card); background: var(--surface); color: inherit; box-shadow: var(--shadow-modal); opacity: 0; transform: translateY(16px); transition: opacity .2s var(--ease), transform .2s var(--ease), overlay .2s allow-discrete, display .2s allow-discrete; }
dialog::backdrop { background: var(--backdrop); backdrop-filter: blur(2px); opacity: 0; transition: opacity .2s var(--ease), overlay .2s allow-discrete, display .2s allow-discrete; }
dialog[open] { opacity: 1; transform: none; transition-duration: .24s; }
dialog[open]::backdrop { opacity: 1; }
@starting-style { dialog[open] { opacity: 0; transform: translateY(16px); } dialog[open]::backdrop { opacity: 0; } }
.body { display: grid; gap: 4px; padding: 20px; }
.foot { display: flex; justify-content: flex-end; gap: 8px; margin-top: 20px; }
.grab { display: none; }
:where([data-theme='dark']) dialog { background: var(--ink-2); }
@media (max-width: 767px) {
  dialog { width: 100%; max-width: none; margin: auto 0 0; overflow: visible; border-radius: 14px 14px 0 0; box-shadow: 0 -.5px 0 var(--line); opacity: 1; transform: translateY(calc(100% + 48px)); touch-action: none; user-select: none; }
  dialog[open] { transform: translateY(var(--pull, 0px)); transition-duration: .32s; }
  dialog.dragging { transition: none; }
  /* Warna panel berlanjut di bawah kakinya saat ditarik ke atas. */
  dialog::after { content: ''; position: absolute; inset: 100% 0 auto; height: 200px; background: inherit; }
  @starting-style { dialog[open] { opacity: 1; transform: translateY(calc(100% + 48px)); } }
  .grab { position: absolute; left: 50%; bottom: 100%; display: grid; place-items: center; width: 88px; height: 44px; margin-left: -44px; padding: 0 0 0; border: 0; background: none; cursor: grab; }
  .grab span { width: 36px; height: 5px; margin-top: 15px; border-radius: 99px; background: #fff; box-shadow: inset 0 -.5px 0 rgb(0 0 0 / .08), 0 0 0 .5px rgb(0 0 0 / .12), 0 1px 2px rgb(0 0 0 / .28); transition: scale .15s var(--ease); }
  .grab:active span { scale: .94; }
  .grab:focus-visible { outline: 0; }
  .grab:focus-visible span { outline: 2px solid var(--ink-10); outline-offset: 2px; }
  .body { padding-bottom: max(24px, calc(12px + env(safe-area-inset-bottom))); }
  h2 { font-size: 20px; line-height: 28px; }
  .foot { flex-direction: column-reverse; }
}
@media (prefers-reduced-motion: reduce) { dialog, dialog[open] { transform: none; } }
</style>
