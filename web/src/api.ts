import { reactive } from 'vue'

export type ProviderID = 'instagram' | 'threads' | 'youtube' | 'tiktok' | 'linkedin' | 'demo'
export type Status = 'draft' | 'scheduled' | 'publishing' | 'published' | 'failed' | 'uncertain'
export type Settings = Record<string, any>

export interface User { id: string; email: string; name: string }
export interface Provider { id: ProviderID; name: string; configured: boolean }
export interface Channel {
  id: string; provider: ProviderID; name: string; username: string; avatar_url: string
  status: 'active' | 'needs_reconnect'; token_expires_at: string | null
  metrics?: 'ready' | 'needs_permission'; replies?: 'ready' | 'needs_permission'; dm: boolean; reply_max?: number; reply_checked_at: string | null; reply_error: string
}
export interface AutoReply {
  id: string; channel_id: string; match: 'word' | 'exact' | 'any'; keywords: string[]; media_id: string; media_label: string
  comment_replies: string[]; dm_text: string; ai: boolean; auto_send: boolean; enabled: boolean
}
export interface ReplyLog {
  id: string; channel_id: string; author: string; comment: string; reply_text: string; ai: boolean
  status: 'sending' | 'retry' | 'sent' | 'failed' | 'uncertain' | 'skipped' | 'dismissed' | 'expired'
  replied: boolean; dm_sent: boolean; error: string; created_at: string
}
export interface ReplyDraft {
  id: string; channel_id: string; caption: string; author: string; comment: string; reply_text: string; dm_text: string
  replied: boolean; dm_sent: boolean; note: string; created_at: string
}
export interface Persona {
  custom: boolean; persona: string; facts: string; pasted: string[]; learned: string; examples: { comment: string; reply: string }[]
  dms: number; captions: number; learned_at: string | null; ready: boolean
}
export interface PlatformPost { id: string; caption: string; thumbnail: string; url: string; comments: number; created_at: string }
export interface Media {
  id: string; filename: string; mime: string; size: number; width: number; height: number; duration_ms: number; archived: boolean
}
export interface Target {
  id: string; channel_id: string; provider: ProviderID; channel_name: string; content: string | null
  settings: Settings; status: Status; url: string; error: string; attempts: number; published_at: string | null
}
export interface Post { id: string; content: string; scheduled_at: string; targets: Target[]; media: Media[] }
export interface Issue { channel_id?: string; channel?: string; message: string }
export interface CreatorInfo {
  creator_nickname: string; privacy_level_options: string[]
  comment_disabled: boolean; duet_disabled: boolean; stitch_disabled: boolean; max_video_post_duration_sec: number
}

export class ApiError extends Error {
  constructor(public status: number, message: string, public issues: Issue[] = []) { super(message) }
}

export const session = reactive<{ user: User | null; loaded: boolean }>({ user: null, loaded: false })

// Jumlah draf balasan yang menunggu persetujuan, untuk ditampilkan di menu.
export const pending = reactive({ count: 0 })
export async function countPending() {
  if (!session.user) { pending.count = 0; return }
  try { pending.count = (await api<{ count: number }>('GET', '/auto-replies/drafts/count')).count } catch { /* dicoba lagi pada putaran berikutnya */ }
}

function toError(status: number, text: string): ApiError {
  try {
    const b = JSON.parse(text)
    return new ApiError(status, b.error ?? 'Terjadi kesalahan', b.issues)
  } catch {
    return new ApiError(status, 'Server tidak memberi jawaban yang bisa dibaca')
  }
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Tidak bisa terhubung ke server')
  }
  if (!res.ok) {
    if (res.status === 401) session.user = null
    throw toError(res.status, await res.text())
  }
  return res.json()
}

// stream membaca jawaban bertahap: {"step"} selama proses, lalu {"result"} atau {"error"}.
export async function stream<T>(path: string, onStep: (text: string) => void): Promise<T> {
  let res: Response
  try { res = await fetch('/api' + path, { method: 'POST' }) } catch { throw new ApiError(0, 'Tidak bisa terhubung ke server') }
  if (!res.ok) {
    if (res.status === 401) session.user = null
    throw toError(res.status, await res.text())
  }
  const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader()
  let rest = ''
  for (;;) {
    const part = await reader.read().catch(() => ({ done: true as const, value: undefined }))
    if (part.done) throw new ApiError(0, 'Koneksi ke server terputus')
    const lines = (rest + part.value).split('\n')
    rest = lines.pop()!
    for (const line of lines) {
      const v = JSON.parse(line) as { step?: string; error?: string; result?: T }
      if (v.error) throw new ApiError(502, v.error)
      if (v.result) return v.result
      if (v.step) onStep(v.step)
    }
  }
}

// fetch belum bisa melaporkan progres unggah, jadi pakai XHR.
export function upload(file: File, onProgress: (pct: number) => void): Promise<Media> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    const form = new FormData()
    form.append('file', file)
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(Math.round((e.loaded / e.total) * 100))
    xhr.onload = () => xhr.status < 300 ? resolve(JSON.parse(xhr.responseText)) : reject(toError(xhr.status, xhr.responseText))
    xhr.onerror = () => reject(new ApiError(0, 'Unggahan terputus'))
    xhr.open('POST', '/api/media')
    xhr.send(form)
  })
}

export const message = (e: unknown) => (e instanceof Error ? e.message : 'Terjadi kesalahan')
export const isVideo = (m: Media) => m.mime.startsWith('video/')
// Alamat pratinjau dibedakan supaya browser tidak memakai cache videonya.
export const mediaURL = (m: Media) => `/api/media/${m.id}/file${m.archived ? '?pratinjau' : ''}`

export const statusLabel: Record<Status, string> = {
  draft: 'Draf', scheduled: 'Terjadwal', publishing: 'Sedang diproses…',
  published: 'Terbit', failed: 'Gagal', uncertain: 'Perlu dicek',
}

// Status post = target yang paling butuh perhatian.
const order: Status[] = ['uncertain', 'failed', 'publishing', 'scheduled', 'draft', 'published']
export const postStatus = (p: Post): Status => order.find((s) => p.targets.some((t) => t.status === s)) ?? 'draft'
export const editable = (p: Post) => p.targets.every((t) => t.status === 'draft' || t.status === 'scheduled')

const pad = (n: number) => String(n).padStart(2, '0')
export const dayKey = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
export const toLocalInput = (d: Date) => `${dayKey(d)}T${pad(d.getHours())}:${pad(d.getMinutes())}`
export const time = (s: string) => new Date(s).toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })
export const dateTime = (s: string) => new Date(s).toLocaleString('id-ID', { weekday: 'long', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' })

const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
const daysAway = (d: Date) => Math.round((startOfDay(d) - startOfDay(new Date())) / 864e5)
export const longDay = (d: Date) => d.toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'long' })
// "Hari ini", "Besok", atau "Sabtu, 26 Des".
export function shortDay(d: Date): string {
  const n = daysAway(d)
  if (n === 0) return 'Hari ini'
  if (n === 1) return 'Besok'
  return d.toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'short' })
}
const relative = new Intl.RelativeTimeFormat('id-ID', { numeric: 'always' })
export function fromNow(s: string): string {
  const min = Math.round((new Date(s).getTime() - Date.now()) / 6e4)
  if (min <= 0) return 'sebentar lagi'
  if (min < 60) return relative.format(min, 'minute')
  if (min < 36 * 60) return relative.format(Math.round(min / 60), 'hour')
  return relative.format(daysAway(new Date(s)), 'day')
}

// Semua post yang relevan untuk ringkasan dan antrean.
export function recentPosts(): Promise<Post[]> {
  const day = 864e5, now = Date.now()
  return api('GET', `/posts?from=${new Date(now - 90 * day).toISOString()}&to=${new Date(now + 365 * day).toISOString()}`)
}
