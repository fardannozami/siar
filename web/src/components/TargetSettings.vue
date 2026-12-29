<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, message, type Channel, type CreatorInfo, type Settings } from '../api'

// seconds: durasi video terpanjang; 0 bila tidak diketahui.
const props = defineProps<{ channel: Channel; hasVideo: boolean; seconds: number }>()
// Alasan post belum boleh terbit; kosong bila sudah boleh.
const emit = defineEmits<{ blocked: [reason: string] }>()
const s = defineModel<Settings>({ required: true })

const info = ref<CreatorInfo | null>(null)
const infoError = ref('')
const privacy: Record<string, string> = {
  PUBLIC_TO_EVERYONE: 'Semua orang', MUTUAL_FOLLOW_FRIENDS: 'Teman', FOLLOWER_OF_CREATOR: 'Pengikut', SELF_ONLY: 'Hanya saya',
}
onMounted(async () => {
  if (props.channel.provider !== 'tiktok') return
  try { info.value = await api<CreatorInfo>('GET', `/channels/${props.channel.id}/creator-info`) }
  catch (e) { infoError.value = message(e) }
})
// Kalimat berbahasa Inggris di bagian TikTok mengikuti Content Sharing Guidelines kata demi kata.
const tooLong = computed(() => { const max = info.value?.max_video_post_duration_sec ?? 0; return max > 0 && props.seconds > max ? `Akun TikTok ini hanya boleh mengunggah video sampai ${max} detik.` : '' })
const undisclosed = computed(() => s.value.commercial && !s.value.your_brand && !s.value.branded_content ? 'You need to indicate if your content promotes yourself, a third party, or both.' : '')
const noPrivate = 'Branded content visibility cannot be set to private.'
const label = computed(() => s.value.branded_content ? 'Paid partnership' : s.value.your_brand ? 'Promotional content' : '')
const blocked = computed(() => {
  if (props.channel.provider !== 'tiktok') return ''
  if (infoError.value) return 'TikTok belum bisa menerima post dari akun ini. Coba lagi nanti.'
  if (!info.value) return 'Memuat opsi akun TikTok…'
  return tooLong.value || undisclosed.value || (s.value.branded_content && s.value.privacy === 'SELF_ONLY' ? noPrivate : '')
})
watch(blocked, (b) => emit('blocked', b), { immediate: true })
const setTags = (e: Event) => { s.value.tags = (e.target as HTMLInputElement).value.split(',').map((t) => t.trim()).filter(Boolean) }
</script>

<template>
  <div class="stack">
    <template v-if="channel.provider === 'instagram'">
      <label class="field">Jenis
        <select v-model="s.type" class="input"><option value="post">Post atau Reel</option><option value="story">Story (tanpa caption)</option></select>
      </label>
      <label v-if="hasVideo && s.type !== 'story'" class="check"><input v-model="s.hide_from_feed" type="checkbox" />Tampilkan Reel hanya di tab Reels</label>
      <label class="check"><input v-model="s.ai_generated" type="checkbox" />Dibuat dengan AI</label>
    </template>

    <template v-else-if="channel.provider === 'threads'">
      <label class="field">Topik (opsional)<input v-model.trim="s.topic" class="input" maxlength="50" /></label>
      <label class="check"><input v-model="s.ai_generated" type="checkbox" />Dibuat dengan AI</label>
    </template>

    <template v-else-if="channel.provider === 'youtube'">
      <label class="field">Judul<input v-model="s.title" class="input" maxlength="100" /></label>
      <label class="field">Privasi
        <select v-model="s.privacy" class="input"><option value="public">Publik</option><option value="unlisted">Tidak publik (punya tautan)</option><option value="private">Pribadi</option></select>
      </label>
      <label class="field">Dibuat untuk anak-anak?
        <select v-model="s.made_for_kids" class="input"><option :value="undefined" disabled>Pilih</option><option :value="false">Tidak</option><option :value="true">Ya</option></select>
      </label>
      <label class="field">Tag, pisahkan dengan koma<input class="input" :value="(s.tags ?? []).join(', ')" @change="setTags" /></label>
      <label class="check"><input v-model="s.ai_generated" type="checkbox" />Memuat konten sintetis atau hasil AI</label>
    </template>

    <template v-else-if="channel.provider === 'linkedin'">
      <label class="field">Siapa yang bisa melihat
        <select v-model="s.visibility" class="input"><option value="PUBLIC">Semua orang</option><option value="CONNECTIONS">Koneksi saja</option></select>
      </label>
    </template>

    <template v-else-if="channel.provider === 'tiktok'">
      <p v-if="infoError" class="error">Opsi TikTok gagal dimuat: {{ infoError }}</p>
      <p v-else-if="!info" class="muted">Memuat opsi akun TikTok…</p>
      <template v-else>
        <p>Diterbitkan ke <strong>{{ info.creator_nickname }}</strong></p>
        <label v-if="!hasVideo" class="field">Judul foto<input v-model="s.title" class="input" maxlength="90" /></label>
        <label class="field">Siapa yang bisa melihat
          <select v-model="s.privacy" class="input">
            <option :value="undefined" disabled>Pilih</option>
            <option v-for="o in info.privacy_level_options" :key="o" :value="o" :disabled="o === 'SELF_ONLY' && s.branded_content" :title="o === 'SELF_ONLY' && s.branded_content ? noPrivate : undefined">{{ privacy[o] ?? o }}</option>
          </select>
          <span v-if="s.branded_content" class="muted small" lang="en">{{ noPrivate }}</span>
        </label>
        <p v-if="tooLong" class="error small" role="alert">{{ tooLong }}</p>
        <div class="row">
          <label class="check"><input v-model="s.allow_comment" type="checkbox" :disabled="info.comment_disabled" />Izinkan komentar</label>
          <template v-if="hasVideo">
            <label class="check"><input v-model="s.allow_duet" type="checkbox" :disabled="info.duet_disabled" />Izinkan Duet</label>
            <label class="check"><input v-model="s.allow_stitch" type="checkbox" :disabled="info.stitch_disabled" />Izinkan Stitch</label>
          </template>
          <label v-else class="check"><input v-model="s.auto_music" type="checkbox" />Tambahkan musik otomatis</label>
        </div>
        <label class="check"><input v-model="s.commercial" type="checkbox" @change="!s.commercial && (s.your_brand = s.branded_content = false)" />Konten ini mempromosikan diri Anda, merek, produk, atau layanan</label>
        <div v-if="s.commercial" class="stack indent">
          <label class="check"><input v-model="s.your_brand" type="checkbox" /><span>Merek Anda<br /><span class="muted small">Anda mempromosikan diri sendiri atau usaha Anda</span></span></label>
          <label class="check" :title="s.privacy === 'SELF_ONLY' ? noPrivate : undefined"><input v-model="s.branded_content" type="checkbox" :disabled="s.privacy === 'SELF_ONLY' && !s.branded_content" /><span>Konten bermerek<br /><span class="muted small">Anda mempromosikan merek lain atau pihak ketiga<template v-if="s.privacy === 'SELF_ONLY'">. <span lang="en">{{ noPrivate }}</span></template></span></span></label>
          <p v-if="undisclosed" class="error small" lang="en">{{ undisclosed }}</p>
          <p v-else class="small" lang="en">Your {{ hasVideo ? 'video' : 'photo' }} will be labeled as '{{ label }}'</p>
        </div>
        <label class="check"><input v-model="s.ai_generated" type="checkbox" />Dibuat dengan AI</label>
        <label class="check"><input v-model="s.consent" type="checkbox" />
          <span lang="en">By posting, you agree to TikTok's
            <template v-if="s.branded_content"><a href="https://www.tiktok.com/legal/page/global/bc-policy/en" target="_blank" rel="noopener">Branded Content Policy</a> and </template>
            <a href="https://www.tiktok.com/legal/page/global/music-usage-confirmation/en" target="_blank" rel="noopener">Music Usage Confirmation</a>.</span>
        </label>
        <p class="muted small">Setelah terkirim, TikTok bisa butuh beberapa menit sebelum post tampil di profil.</p>
      </template>
    </template>
  </div>
</template>

<style scoped>
.stack { gap: 12px; }
.indent { padding-left: 28px; }
</style>
