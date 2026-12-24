<script setup lang="ts">
// Ringkasan di atas kalender: hanya menampilkan yang relevan untuk keadaan sekarang.
import { computed } from 'vue'
import Icon from './Icon.vue'
import MediaThumb from './MediaThumb.vue'
import PlatformBadge from './PlatformBadge.vue'
import { fromNow, postStatus, shortDay, time, type Channel, type Post } from '../api'

const props = defineProps<{ posts: Post[]; channels: Channel[] }>()
const next = computed(() => props.posts.find((p) => ['scheduled', 'publishing'].includes(postStatus(p))))
const trouble = computed(() => props.posts.filter((p) => ['failed', 'uncertain'].includes(postStatus(p))).length)
const expired = computed(() => props.channels.filter((c) => c.status === 'needs_reconnect'))
const starting = computed(() => !props.posts.length)
const linked = computed(() => props.channels.length > 0)
</script>

<template>
  <div v-if="starting || next || trouble || expired.length" class="overview">
    <RouterLink v-if="expired.length" to="/channels" class="alert"><span>Izin {{ expired.map((c) => c.name).join(', ') }} berakhir. Hubungkan ulang.</span><Icon name="next" /></RouterLink>
    <RouterLink v-if="trouble" to="/queue?tab=attention" class="alert"><span>{{ trouble }} post bermasalah dan perlu dicek.</span><Icon name="next" /></RouterLink>

    <section v-if="starting" class="card start">
      <div class="intro"><h2>Mulai menjadwalkan</h2><p class="muted">Tulis sekali, terbit di semua akun pada waktu yang Anda pilih.</p></div>
      <ol>
        <li><component :is="linked ? 'div' : 'RouterLink'" to="/channels" class="step" :class="{ done: linked }">
          <span class="mark"><Icon v-if="linked" name="check" :size="14" /><template v-else>1</template></span>
          <span class="what">{{ linked ? `${channels.map((c) => c.name).join(', ')} terhubung` : 'Hubungkan akun media sosial' }}</span><Icon v-if="!linked" name="next" /></component></li>
        <li><RouterLink to="/compose" class="step"><span class="mark">2</span><span class="what">Tulis post pertama</span><Icon name="next" /></RouterLink></li>
      </ol>
    </section>

    <RouterLink v-else-if="next" :to="`/posts/${next.id}`" class="card next">
      <span class="info">
        <span class="muted">Terbit {{ fromNow(next.scheduled_at) }}</span>
        <span class="figure num">{{ shortDay(new Date(next.scheduled_at)) }}, {{ time(next.scheduled_at) }}</span>
        <span class="text">{{ next.content || next.media[0]?.filename || 'Tanpa teks' }}</span>
        <span class="logos"><PlatformBadge v-for="t in next.targets" :id="t.provider" :key="t.id" /></span>
      </span>
      <span v-if="next.media[0]" class="thumb"><MediaThumb :media="next.media[0]" /></span>
    </RouterLink>
  </div>
</template>

<style scoped>
.overview { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; margin-bottom: 24px; }
.alert { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 44px; padding: 10px 12px 10px 16px; border-radius: var(--r-card); background: var(--red-3); color: var(--red-11); text-decoration: none; transition: scale .15s var(--ease); }
.next { display: flex; justify-content: space-between; gap: 16px; padding: 20px; text-decoration: none; transition: scale .15s var(--ease), background-color .15s var(--ease); }
.alert:active, .next:active { scale: .99; }
.info { display: grid; justify-items: start; align-content: start; min-width: 0; }
.figure { font-size: 24px; line-height: 32px; letter-spacing: -.02em; }
.text { max-width: 100%; margin-top: 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-11); }
.logos { display: flex; gap: 4px; margin-top: 12px; }
.thumb { flex: none; width: 96px; height: 112px; border-radius: var(--r); box-shadow: 0 0 0 .5px var(--line); overflow: hidden; }
.intro { display: grid; gap: 2px; padding: 20px 20px 12px; }
ol { margin: 0; padding: 0 8px 8px; list-style: none; }
.step { display: flex; align-items: center; gap: 12px; min-height: 48px; padding: 0 12px; border-radius: var(--r); text-decoration: none; transition: background-color .15s var(--ease); }
.step > svg { color: var(--ink-9); }
.what { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mark { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 99px; background: var(--ink-4); font-size: 12px; line-height: 16px; }
.done { color: var(--ink-11); }
.done .mark { background: var(--green-3); color: var(--green-11); }
a.step:active { background: var(--hover); }
@media (hover: hover) and (pointer: fine) { .next:hover, a.step:hover { background: var(--hover); } }
</style>
