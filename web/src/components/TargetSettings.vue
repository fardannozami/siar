<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, message, type Channel, type CreatorInfo, type Settings } from '../api'

const props = defineProps<{ channel: Channel; hasVideo: boolean }>()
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
            <option v-for="o in info.privacy_level_options" :key="o" :value="o" :disabled="o === 'SELF_ONLY' && s.branded_content">{{ privacy[o] ?? o }}</option>
          </select>
        </label>
        <div class="row">
          <label class="check"><input v-model="s.allow_comment" type="checkbox" :disabled="info.comment_disabled" />Izinkan komentar</label>
          <template v-if="hasVideo">
            <label class="check"><input v-model="s.allow_duet" type="checkbox" :disabled="info.duet_disabled" />Izinkan Duet</label>
            <label class="check"><input v-model="s.allow_stitch" type="checkbox" :disabled="info.stitch_disabled" />Izinkan Stitch</label>
          </template>
          <label v-else class="check"><input v-model="s.auto_music" type="checkbox" />Tambahkan musik otomatis</label>
        </div>
        <label class="check"><input v-model="s.commercial" type="checkbox" @change="!s.commercial && (s.your_brand = s.branded_content = false)" />Konten ini mempromosikan merek, produk, atau layanan</label>
        <div v-if="s.commercial" class="stack indent">
          <label class="check"><input v-model="s.your_brand" type="checkbox" /><span>Merek Anda<br /><span class="muted small">Akan dilabeli "Promotional content"</span></span></label>
          <label class="check"><input v-model="s.branded_content" type="checkbox" /><span>Konten bermerek<br /><span class="muted small">Akan dilabeli "Paid partnership"; tidak boleh privat</span></span></label>
          <p v-if="!s.your_brand && !s.branded_content" class="error small">Pilih minimal satu.</p>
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
    <p v-else class="muted">Kanal ini tidak punya pengaturan tambahan.</p>
  </div>
</template>

<style scoped>
.stack { gap: 12px; }
.indent { padding-left: 28px; }
</style>
