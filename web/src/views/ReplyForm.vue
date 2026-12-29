<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Failed from '../components/Failed.vue'
import Icon from '../components/Icon.vue'
import Segmented from '../components/Segmented.vue'
import Skeleton from '../components/Skeleton.vue'
import { api, message, type AutoReply, type Channel, type PlatformPost } from '../api'
import { ask } from '../confirm'

const route = useRoute()
const router = useRouter()
const id = route.params.id as string | undefined
const channels = ref<Channel[]>([])
const posts = ref<PlatformPost[]>([])
const postsError = ref('')
const loading = ref(true)
const loadError = ref('')
const error = ref('')
const busy = ref(false)
const form = reactive({ channel_id: '', match: 'word' as string, keywords: '', scope: 'all', media_id: '', media_label: '', reply: true, how: 'text' as string, review: true, replies: [''], dm: true, dm_text: '', enabled: true })

const channel = computed(() => channels.value.find((c) => c.id === form.channel_id))
const modes = [{ id: 'word', label: 'Memuat kata' }, { id: 'exact', label: 'Persis sama' }, { id: 'any', label: 'Semua' }]
const hint = computed(() => ({
  word: 'Pisahkan dengan koma. Kata "link" cocok dengan "Minta LINK dong", tetapi tidak dengan "linkedin".',
  exact: 'Pisahkan dengan koma. Komentar harus hanya berisi kata itu.', any: '',
}[form.match]))

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [cs, rules] = await Promise.all([api<Channel[]>('GET', '/channels'), api<AutoReply[]>('GET', '/auto-replies')])
    channels.value = cs.filter((c) => c.replies === 'ready' && c.status === 'active')
    const r = rules.find((x) => x.id === id)
    if (id && !r) throw new Error('Aturan tidak ditemukan')
    if (r) Object.assign(form, {
      channel_id: r.channel_id, match: r.match, keywords: r.keywords.join(', '), scope: r.media_id ? 'one' : 'all', media_id: r.media_id, media_label: r.media_label,
      reply: r.ai || r.comment_replies.length > 0, how: r.ai ? 'ai' : 'text', review: !r.auto_send, replies: r.comment_replies.length ? r.comment_replies : [''], dm: !!r.dm_text, dm_text: r.dm_text, enabled: r.enabled,
    })
    else form.channel_id = channels.value[0]?.id ?? ''
  } catch (e) { loadError.value = message(e) } finally { loading.value = false }
}
onMounted(load)

async function loadPosts() {
  postsError.value = ''
  posts.value = []
  try { posts.value = await api('GET', `/channels/${form.channel_id}/media`) } catch (e) { postsError.value = message(e) }
}
watch(() => [form.scope, form.channel_id], () => { if (form.scope === 'one' && form.channel_id) loadPosts() })
const label = (p: PlatformPost) => p.caption.split('\n')[0] || 'Tanpa caption'
const choose = (p: PlatformPost) => { form.media_id = p.id; form.media_label = label(p) }

async function save() {
  error.value = ''
  if (form.scope === 'one' && !form.media_id) { error.value = 'Pilih salah satu post.'; return }
  busy.value = true
  try {
    await api(id ? 'PUT' : 'POST', `/auto-replies${id ? `/${id}` : ''}`, {
      channel_id: form.channel_id, match: form.match, keywords: form.keywords.split(','), enabled: form.enabled,
      media_id: form.scope === 'one' ? form.media_id : '', media_label: form.media_label,
      ai: form.reply && form.how === 'ai', auto_send: form.reply && form.how === 'ai' && !form.review, comment_replies: form.reply && form.how === 'text' ? form.replies : [], dm_text: form.dm && channel.value?.dm ? form.dm_text : '',
    })
    router.push('/replies')
  } catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function remove() {
  if (!(await ask({ title: 'Hapus aturan ini?', text: 'Komentar baru tidak akan dibalas lagi oleh aturan ini. Riwayatnya tetap ada.', action: 'Hapus', danger: true }))) return
  try { await api('DELETE', `/auto-replies/${id}`); router.push('/replies') } catch (e) { error.value = message(e) }
}
</script>

<template>
  <div class="col page">
    <RouterLink to="/replies" class="up wide"><Icon name="prev" />Balas otomatis</RouterLink>
    <header class="head"><h1>{{ id ? 'Ubah aturan' : 'Aturan baru' }}</h1></header>
    <Failed v-if="loadError" :text="loadError" @retry="load" />
    <Skeleton v-else-if="loading" :rows="3" />
    <div v-else-if="!channels.length" class="empty"><strong>Belum ada akun yang siap</strong><span>Beri izin membaca komentar di halaman Balas otomatis.</span></div>
    <form v-else class="stack form" @submit.prevent="save">
      <label v-if="channels.length > 1" class="field">Akun
        <select v-model="form.channel_id" class="input" @change="form.media_id = ''"><option v-for="c in channels" :key="c.id" :value="c.id">{{ c.name }}{{ c.username ? ` (@${c.username})` : '' }}</option></select>
      </label>

      <div class="field"><span>Komentar yang dibalas</span><Segmented v-model="form.match" :options="modes" label="Jenis filter komentar" /></div>
      <label v-if="form.match !== 'any'" class="field">Kata kunci<input v-model="form.keywords" class="input" placeholder="link, harga, mau" required autocapitalize="off" /><span class="muted small">{{ hint }}</span></label>

      <div class="field"><span>Berlaku di</span><Segmented v-model="form.scope" :options="[{ id: 'all', label: 'Semua post' }, { id: 'one', label: 'Satu post' }]" label="Berlaku di" />
        <template v-if="form.scope === 'one'">
          <p v-if="postsError" class="error small" role="alert">{{ postsError }}</p>
          <div v-else-if="posts.length" class="posts" role="radiogroup" aria-label="Pilih post">
            <button v-for="p in posts" :key="p.id" type="button" role="radio" :aria-checked="p.id === form.media_id" class="post" @click="choose(p)">
              <img v-if="p.thumbnail" :src="p.thumbnail" alt="" loading="lazy" referrerpolicy="no-referrer" /><span v-else class="blank"><Icon name="image" /></span>
              <span class="cap">{{ label(p) }}</span>
            </button>
          </div>
          <p v-else class="muted small">Memuat post…</p>
        </template>
      </div>

      <section class="card">
        <label class="toggle"><span>Balas komentarnya</span><input v-model="form.reply" type="checkbox" class="switch" role="switch" /></label>
        <div v-if="form.reply" class="inner stack">
          <Segmented v-model="form.how" :options="[{ id: 'text', label: 'Tulis sendiri' }, { id: 'ai', label: 'Ditulis AI' }]" label="Penulis balasan" />
          <template v-if="form.how === 'ai'">
            <label class="toggle review"><span>Periksa dulu sebelum dikirim</span><input v-model="form.review" type="checkbox" class="switch" role="switch" /></label>
            <p class="muted small">{{ form.review ? `AI menulis draf dengan gaya bicara Anda. Balasan${channel?.dm && form.dm ? ' dan DM' : ''} baru terkirim setelah Anda setujui di halaman Balas otomatis.` : 'AI membalas tiap komentar dengan gaya bicara Anda dan langsung tayang tanpa diperiksa.' }} Spam, hinaan, dan pertanyaan yang tidak bisa dijawabnya dilewati. <RouterLink :to="`/replies/persona?channel=${form.channel_id}`">Atur layanan dan gaya bicaranya</RouterLink></p>
          </template>
          <template v-else>
          <div v-for="(_, i) in form.replies" :key="i" class="variant">
            <textarea v-model="form.replies[i]" class="input" :aria-label="`Balasan ${i + 1}`" :placeholder="channel?.dm ? 'Sudah aku kirim lewat DM ya {username}' : 'Makasih {username}, ini tautannya: https://…'" :maxlength="channel?.reply_max" />
            <button v-if="form.replies.length > 1" type="button" class="btn pill icon" :aria-label="`Hapus balasan ${i + 1}`" @click="form.replies.splice(i, 1)"><Icon name="close" /></button>
          </div>
          <div class="more"><button v-if="form.replies.length < 20" type="button" class="btn pill" @click="form.replies.push('')"><Icon name="plus" />Variasi</button><span class="muted small">Siar memilih satu variasi secara acak.</span></div>
          </template>
        </div>
      </section>
      <section v-if="channel?.dm" class="card">
        <label class="toggle"><span>Kirim DM ke penulisnya</span><input v-model="form.dm" type="checkbox" class="switch" role="switch" /></label>
        <div v-if="form.dm" class="inner"><textarea v-model="form.dm_text" class="input" aria-label="Isi DM" placeholder="Hai {username}, ini tautannya: https://…" maxlength="950" /></div>
      </section>
      <p class="muted small">Tulis {username} untuk menyebut penulis komentar. Aturan hanya berlaku untuk komentar yang masuk setelah disimpan.</p>

      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <div class="actions"><button class="btn primary" :disabled="busy">{{ id ? 'Simpan perubahan' : 'Simpan dan aktifkan' }}</button><button v-if="id" type="button" class="btn danger" @click="remove">Hapus aturan</button></div>
    </form>
  </div>
</template>

<style scoped>
.col { max-width: 640px; margin: 0 auto; }
.up { display: inline-flex; align-items: center; gap: 4px; margin-bottom: 12px; color: var(--ink-11); text-decoration: none; }
.form { gap: 24px; }
.field { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; justify-items: start; }
.field > .input { width: 100%; }
.posts { display: grid; grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)); gap: 8px; width: 100%; max-height: 360px; padding: 2px; overflow: auto; }
.post { display: grid; gap: 6px; min-width: 0; padding: 4px; border: 0; border-radius: var(--r-card); background: none; text-align: left; cursor: pointer; }
.post img, .blank { display: grid; place-items: center; width: 100%; aspect-ratio: 1; border-radius: var(--r); object-fit: cover; background: var(--ink-3); color: var(--ink-10); }
.post[aria-checked='true'] { background: var(--ink-4); box-shadow: 0 0 0 1.5px var(--ink-12); }
.cap { overflow: hidden; font-size: 12px; line-height: 16px; text-overflow: ellipsis; white-space: nowrap; }
.toggle { padding: 8px 16px; }
.review { padding: 0; }
.inner { padding: 4px 16px 16px; gap: 12px; justify-items: start; }
.inner > :not(.track) { width: 100%; }
.variant { display: flex; align-items: flex-start; gap: 8px; }
.more { display: flex; align-items: center; gap: 12px; }
.actions { display: flex; gap: 8px; }
@media (max-width: 767px) { .wide { display: none; } .actions { display: grid; } .field > .track { width: 100%; } }
</style>
