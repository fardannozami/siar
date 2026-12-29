# Siar

Penjadwal post media sosial self-hosted untuk Instagram, Threads, YouTube, TikTok, dan LinkedIn. Backend Go, frontend Vue 3, database PostgreSQL. Hasil build berupa satu binary.

Konsepnya terinspirasi [Postiz](https://github.com/gitroomhq/postiz-app). Kodenya ditulis dari dokumentasi resmi tiap platform; tidak ada kode Postiz (AGPL-3.0) yang dipakai.

## Menjalankan

```sh
cp .env.example .env      # isi APP_KEY: openssl rand -hex 32
make build                # butuh Go 1.27.5+ dan Bun
make db                   # PostgreSQL di port 5433
./bin/siar                # http://localhost:8080
```

Pengguna pertama yang mendaftar menjadi pemilik. Set `DEMO=true` untuk mencoba dengan kanal tiruan tanpa kredensial.

Semua lewat Docker: `docker compose --profile app up -d --build`.

Pengembangan frontend: jalankan `make run` dan `make dev-web` bersamaan. Tes: `make test`.

## Menyiapkan platform

Redirect URI: `{PUBLIC_URL}/api/oauth/{platform}/callback`.

| Platform | Daftar di | Izin | Catatan |
|---|---|---|---|
| Instagram | Meta for Developers, "Instagram API with Instagram Login" | `instagram_business_basic`, `instagram_business_content_publish` | Hanya akun Business/Creator |
| Threads | Meta for Developers, Threads API | `threads_basic`, `threads_content_publish` | Sebelum disetujui, hanya untuk tester |
| YouTube | Google Cloud, YouTube Data API v3 | `youtube.upload`, `youtube.readonly` | Kuota bawaan 100 unggahan per hari |
| TikTok | TikTok for Developers, Login Kit + Content Posting API (Direct Post) | `user.info.basic`, `video.publish` | Sebelum lolos audit, hanya bisa posting privat |
| LinkedIn | LinkedIn Developers | `openid`, `profile`, `w_member_social` | Halaman perusahaan butuh Community Management API dan `LINKEDIN_PAGES=true` |

`PUBLIC_URL` harus HTTPS dan bisa diakses dari internet untuk Instagram, media Threads, dan foto TikTok, karena platform itu mengunduh media dari server ini. Foto TikTok juga butuh verifikasi domain di portalnya. Di laptop, pakai tunnel seperti `cloudflared`.

Meta juga meminta alamat yang dipanggil saat pengguna mencabut izin atau meminta datanya dihapus. Untuk Instagram dan Threads, isi:

- Deauthorize callback URL: `{PUBLIC_URL}/api/oauth/{platform}/deauthorize`
- Data deletion request URL: `{PUBLIC_URL}/api/oauth/{platform}/delete`

TikTok juga meminta ketentuan layanan: `{PUBLIC_URL}/terms`. Meta meminta alamat kebijakan privasi dan penghapusan data sebelum aplikasi bisa dijadikan Live. Isi `CONTACT_EMAIL`, lalu pakai `{PUBLIC_URL}/privacy` dan `{PUBLIC_URL}/data-deletion`. Email itu tampil untuk umum. Setelah diisi, pengunjung yang belum masuk juga melihat beranda publik di `/`, bukan halaman masuk. Sesuaikan isinya di `internal/httpapi/privacy.html` bila server Anda memperlakukan data secara berbeda.

## Masuk dengan Google

Buat OAuth client jenis Web application di Google Cloud Console (Google Auth Platform > Clients), isi redirect URI `{PUBLIC_URL}/api/auth/google/callback`, lalu isi `GOOGLE_CLIENT_ID` dan `GOOGLE_CLIENT_SECRET`. Siar hanya meminta `openid`, `email`, dan `profile`, dan tidak menyimpan token Google.

Akun yang sudah ada dihubungkan dari halaman Akun dengan kata sandi. Email yang sama tidak otomatis disambungkan, karena email pendaftar dengan kata sandi tidak diverifikasi. Akun Google baru hanya bisa mendaftar bila `ALLOW_REGISTRATION=true` atau belum ada pengguna.

## Cara kerja

- `internal/provider`: OAuth, validasi, dan publikasi tiap platform. Menambah platform berarti mengimplementasikan interface `Provider`.
- `internal/worker`: mengambil target jatuh tempo dari PostgreSQL (`FOR UPDATE SKIP LOCKED`) dan memanggil `Step` sampai selesai. Beberapa proses boleh berjalan bersamaan bila berbagi `DATA_DIR`.
- `internal/store`: SQL dan migrasi, dijalankan otomatis saat start.
- `internal/httpapi`: API JSON dan penyajian frontend.

**Video lama.** Video dihapus dari server 7 hari setelah terbit di semua kanalnya, dan riwayatnya memakai satu gambar pratinjau. Post yang gagal, perlu dicek, atau masih draf menahan videonya. Butuh ffmpeg; tanpa itu videonya dibiarkan.

**Mencegah post ganda.** Progres disimpan sebelum setiap langkah yang tidak bisa dibatalkan. Bila koneksi putus tepat saat menerbitkan dan platform tidak menyediakan cara memeriksanya, status menjadi "Perlu dicek" dan tidak diulang otomatis. Kegagalan sementara lain diulang sampai 8 kali.

**Balas otomatis.** Aturan mencocokkan kata di komentar, lalu membalas komentarnya, mengirim DM, atau keduanya. Komentar diperiksa berkala tanpa webhook. Tiap komentar dicatat sebelum dibalas, jadi tidak ada balasan ganda walau server mati di tengah jalan. Izin tambahannya hanya diminta saat fitur ini diaktifkan.

| Platform | Diperiksa tiap | DM | Izin tambahan |
|---|---|---|---|
| Instagram | 1 menit | Ya, sekali per orang dalam 7 hari sejak komentarnya | `instagram_business_manage_comments`, `instagram_business_manage_messages` |
| Threads | 5 menit | Tidak ada API-nya | `threads_read_replies`, `threads_manage_replies` |
| YouTube | 5 menit | Tidak ada API-nya | `youtube.force-ssl` |
| LinkedIn, hanya halaman perusahaan | 1 jam, 10 post terbaru | Tidak ada | `r_organization_social`, `r_organization_social_feed`, `w_organization_social_feed` |

**Balasan AI.** Aturan bisa menyerahkan isi balasan komentar ke AI. Hasilnya berupa draf di Balas otomatis > Perlu disetujui: pengguna mengirim, mengubah, meminta versi lain, atau mengabaikannya, dan draf ditutup setelah 7 hari. Pengiriman tanpa persetujuan harus dipilih sendiri per aturan. Draf bisa dilihat lewat MCP, tetapi hanya bisa disetujui di web. Tiap pengguna memasukkan kunci API-nya sendiri di Balas otomatis > Balasan AI: Google Gemini, Groq, OpenRouter, Mistral, Claude, OpenAI, atau layanan lain yang kompatibel dengan OpenAI. Kunci dienkripsi dan tidak pernah dikirim kembali ke browser. Alamat di jaringan server (mis. Ollama) butuh `AI_ALLOW_LOCAL=true`. Bila model pilihan sedang penuh atau tidak menjawab dalam 25 detik, Siar mencoba model bawaan lain di layanan yang sama (Gemini, Groq, dan model gratis OpenRouter). Persona bawaan tiap kanal dipelajari dari balasan komentar, DM, dan caption yang ditulis pemilik akun, lalu bisa diedit bebas. Kiriman otomatis Siar tidak ikut dipelajari. Dari DM, hanya pesan pemilik akun yang dipakai: pesan lawan bicara tidak dikirim, pesan berisi nomor, surel, tautan, atau sandi dibuang, dan isinya tidak disimpan maupun dijadikan contoh balasan. Persona, contoh balasan, dan info yang boleh dijawab bisa diubah serta dicoba di halaman yang sama. AI melewati spam, hinaan, dan pertanyaan yang tidak bisa dijawabnya. Balasan yang memuat tautan atau akun yang tidak ada di persona, info, atau caption tidak dikirim. Batasnya 200 komentar per kanal dalam 24 jam. Isi komentar, nama penulis, caption, dan contoh balasan dikirim ke layanan yang dipilih; paket gratis Gemini memakainya untuk melatih produk Google.

**Asisten AI (MCP).** `/mcp` menyajikan Siar lewat MCP Streamable HTTP. Buat token di menu Asisten AI dengan memasukkan kata sandi; halamannya menampilkan konfigurasi untuk Claude Code, Codex, OpenCode, Command Code, Antigravity, Cursor, VS Code, dan aplikasi lain.

Alatnya: `list_channels`, `list_media`, `request_media_upload`, `list_posts`, `get_post`, `create_post`, `update_post`, `delete_post`, `retry_target`. Untuk komentar: `list_platform_posts`, `list_comments`, `reply_comment` (membalas atau mengirim DM saat itu juga), serta `list_auto_replies`, `save_auto_reply`, `delete_auto_reply` untuk aturan otomatis. Balasan langsung masuk ke riwayat yang sama, jadi aturan tidak membalas komentar itu lagi. Untuk metrik: `compare_posts`, `get_post_metrics`, dan `get_account_metrics`; butuh izin tambahan yang diminta lewat `/api/oauth/{platform}/start?metrics=1`: `instagram_business_manage_insights` di Instagram `threads_manage_insights` di Threads, `yt-analytics.readonly` di YouTube (aktifkan juga YouTube Analytics API di Google Cloud), `video.list` dan `user.info.stats` di TikTok, serta `r_organization_social` dan `rw_organization_admin` untuk halaman LinkedIn. Token bisa dibuat dengan akses penuh atau hanya baca; token hanya baca tidak mendapat alat yang mengubah, menerbitkan, atau mengirim apa pun. Token hanya disimpan sebagai hash dan bisa dicabut kapan saja. Klien yang hanya mendukung login OAuth belum bisa dipakai.

**Keamanan.** Server hanya mendengarkan di `127.0.0.1`; buka ke internet lewat tunnel atau reverse proxy HTTPS. Bila proxy berjalan di mesin lain, isi `TRUSTED_PROXIES` supaya pembatas login mengenali IP asli pengunjung. Lokasi GPS dan metadata lain dihapus dari foto dan video saat diunggah. Kata sandi, sesi perangkat, dan penghapusan akun dikelola di halaman Akun. Token OAuth dienkripsi AES-256-GCM dengan kunci turunan `APP_KEY`. Cadangkan `APP_KEY`: bila hilang, semua kanal harus dihubungkan ulang.

**Deploy.** Setiap push ke `main` menjalankan tes, membuat image ARM64 di GHCR, lalu memasangnya di server lewat `deploy/siar-deploy`; bila versi baru gagal berjalan, versi sebelumnya dipasang lagi. Perubahan `docker-compose.yml`, `.env`, dan `deploy/siar-deploy` tetap harus disalin ke server secara manual.

## Belum ada

TikTok tidak menyediakan API komentar, LinkedIn tidak membuka komentar dan metrik profil pribadi, dan DM hanya bisa dikirim lewat Instagram; semuanya batasan platform.

Halaman analitik di web, workspace tim, thumbnail YouTube, pembuatan konten dengan AI, dan penyimpanan S3.
