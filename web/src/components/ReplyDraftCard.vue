<script setup lang="ts">
import { ref } from 'vue'
import Icon from './Icon.vue'
import PlatformBadge from './PlatformBadge.vue'
import { api, message, shortDay, time, type Channel, type ReplyDraft } from '../api'

const props = defineProps<{ draft: ReplyDraft; channel?: Channel }>()
const emit = defineEmits<{ done: [] }>()
// Disalin sekali, supaya pemuatan berkala tidak menimpa teks yang sedang diedit.
const text = ref(props.draft.reply_text)
const dm = ref(props.draft.dm_text)
const busy = ref('')
const error = ref('')
const who = props.draft.author.startsWith('urn:') ? 'Pengguna LinkedIn' : props.draft.author || 'Tanpa nama'
const path = `/auto-replies/drafts/${props.draft.id}`

async function run(name: string, f: () => Promise<void>) {
  if (busy.value) return
  busy.value = name
  error.value = ''
  try { await f() } catch (e) { error.value = message(e) } finally { busy.value = '' }
}
const send = () => run('send', async () => {
  const r = await api<{ status: string; error: string }>('POST', `${path}/send`, { reply_text: text.value, dm_text: dm.value })
  if (r.status === 'failed') error.value = `Belum terkirim. ${r.error}`
  emit('done')
})
const rewrite = () => run('rewrite', async () => { text.value = (await api<{ reply_text: string }>('POST', `${path}/rewrite`)).reply_text })
const dismiss = () => run('dismiss', async () => { await api('DELETE', path); emit('done') })
</script>

<template>
  <article class="card pad draft" :aria-label="`Draf balasan untuk ${who}`">
    <div class="line"><span class="who"><PlatformBadge v-if="channel" :id="channel.provider" /><span>{{ who }}</span></span><span class="muted small num">{{ shortDay(new Date(draft.created_at)) }}, {{ time(draft.created_at) }}</span></div>
    <p v-if="draft.caption" class="muted small caption">Di post: {{ draft.caption }}</p>
    <p class="said">{{ draft.comment }}</p>
    <p v-if="draft.replied" class="muted small">Balasan komentar sudah terkirim. Tinggal DM.</p>
    <label v-else class="field">Balasan<textarea v-model="text" class="input" :maxlength="channel?.reply_max" :disabled="!!busy" /></label>
    <label v-if="draft.dm_text && !draft.dm_sent" class="field">DM<textarea v-model="dm" class="input" maxlength="950" :disabled="!!busy" /></label>
    <p v-if="error" class="error small" role="alert">{{ error }}</p>
    <p v-else-if="draft.note" class="muted small">{{ draft.note }}</p>
    <div class="row">
      <button class="btn primary" :disabled="!!busy || !((!draft.replied && text.trim()) || (draft.dm_text && !draft.dm_sent && dm.trim()))" @click="send"><Icon name="check" />{{ busy === 'send' ? 'Mengirim…' : 'Kirim' }}</button>
      <button v-if="!draft.replied" class="btn" :disabled="!!busy" @click="rewrite">{{ busy === 'rewrite' ? 'Menulis…' : 'Tulis ulang' }}</button>
      <button class="btn" :disabled="!!busy" @click="dismiss">Abaikan</button>
    </div>
  </article>
</template>

<style scoped>
.draft { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.line { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.line .num { flex: none; }
.who { display: flex; align-items: center; gap: 8px; min-width: 0; }
.who span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.caption { display: -webkit-box; overflow: hidden; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow-wrap: anywhere; }
.said { overflow-wrap: anywhere; white-space: pre-line; }
textarea.input { min-height: 60px; }
</style>
