import { reactive } from 'vue'

export type ProviderID = 'instagram' | 'threads' | 'youtube' | 'tiktok' | 'linkedin' | 'demo'
export type Status = 'draft' | 'scheduled' | 'publishing' | 'published' | 'failed' | 'uncertain'
export type Settings = Record<string, any>

export interface User { id: string; email: string; name: string }
export interface Provider { id: ProviderID; name: string; configured: boolean }
export interface Channel {
  id: string; provider: ProviderID; name: string; username: string; avatar_url: string
  status: 'active' | 'needs_reconnect'; token_expires_at: string | null
}
export interface Media {
  id: string; filename: string; mime: string; size: number; width: number; height: number; duration_ms: number
}
export interface Target {
  id: string; channel_id: string; provider: ProviderID; channel_name: string; content: string | null
  settings: Settings; status: Status; url: string; error: string; attempts: number; published_at: string | null
}
export interface Post { id: string; content: string; scheduled_at: string; targets: Target[]; media: Media[] }
export interface Issue { channel_id?: string; channel?: string; message: string }
export interface CreatorInfo {
  creator_nickname: string; privacy_level_options: string[]
  comment_disabled: boolean; duet_disabled: boolean; stitch_disabled: boolean
}

export class ApiError extends Error {
  constructor(public status: number, message: string, public issues: Issue[] = []) { super(message) }
}

export const session = reactive<{ user: User | null; loaded: boolean }>({ user: null, loaded: false })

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
export const mediaURL = (m: Media) => `/api/media/${m.id}/file`

export const statusLabel: Record<Status, string> = {
  draft: 'Draf', scheduled: 'Terjadwal', publishing: 'Diterbitkan…',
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
