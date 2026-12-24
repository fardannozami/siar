import { reactive } from 'vue'

export interface Ask { title: string; text: string; action: string; danger?: boolean }

// Satu dialog konfirmasi untuk seluruh aplikasi; ditampilkan oleh ConfirmDialog.vue.
export const pending = reactive<{ ask: Ask | null; done: (ok: boolean) => void }>({ ask: null, done: () => {} })

export function ask(a: Ask): Promise<boolean> {
  pending.done(false)
  return new Promise((resolve) => { pending.ask = a; pending.done = resolve })
}
