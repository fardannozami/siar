// Alasan dari server setelah kembali dari Google; lihat internal/httpapi/google.go.
const reasons: Record<string, string> = {
  failed: 'Masuk dengan Google gagal. Coba lagi.',
  denied: 'Izin Google tidak diberikan.',
  unverified: 'Email akun Google ini belum diverifikasi.',
  closed: 'Pendaftaran ditutup, dan akun Google ini belum terhubung ke akun Siar.',
  exists: 'Email ini sudah punya akun Siar. Masuk dengan kata sandi, lalu hubungkan Google di halaman Akun.',
  used: 'Akun Google ini sudah terhubung ke akun Siar lain.',
}
export const googleError = (code: unknown) => (typeof code === 'string' ? reasons[code] ?? '' : '')
