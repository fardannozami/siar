// Cara tiap aplikasi mendaftarkan server MCP jarak jauh dengan token di header.
export interface Assistant { id: string; label: string; where: string; note?: string; config: (url: string, token: string) => string }

const json = (v: unknown) => JSON.stringify(v, null, 2)
const auth = (token: string) => ({ Authorization: `Bearer ${token}` })

export const assistants: Assistant[] = [
  { id: 'claude', label: 'Claude Code', where: 'Jalankan di terminal',
    config: (url, t) => `claude mcp add --scope user --transport http siar ${url} --header "Authorization: Bearer ${t}"` },
  { id: 'codex', label: 'Codex', where: 'Tambahkan di akhir ~/.codex/config.toml',
    config: (url, t) => `[mcp_servers.siar]\nurl = "${url}"\nhttp_headers = { Authorization = "Bearer ${t}" }` },
  { id: 'opencode', label: 'OpenCode', where: 'Jalankan di terminal',
    config: (url, t) => `opencode mcp add --global --url ${url} --header "Authorization=Bearer ${t}" siar` },
  { id: 'commandcode', label: 'Command Code', where: 'Jalankan di terminal',
    // Bentuk singkat -t salah dibaca oleh versi 1.88, jadi pakai --transport.
    config: (url, t) => `cmd mcp add --transport http --scope user siar ${url} --header "Authorization: Bearer ${t}"` },
  { id: 'antigravity', label: 'Antigravity', where: 'Tempel di ~/.gemini/config/mcp_config.json', note: 'Kalau file itu sudah berisi server lain, tambahkan hanya bagian "siar" ke dalam mcpServers.',
    config: (url, t) => json({ mcpServers: { siar: { serverUrl: url, headers: auth(t) } } }) },
  { id: 'cursor', label: 'Cursor', where: 'Tempel di ~/.cursor/mcp.json', note: 'Kalau file itu sudah berisi server lain, tambahkan hanya bagian "siar" ke dalam mcpServers.',
    config: (url, t) => json({ mcpServers: { siar: { url, headers: auth(t) } } }) },
  { id: 'vscode', label: 'VS Code', where: 'Buka perintah "MCP: Open User Configuration", lalu tempel', note: 'Kalau file itu sudah berisi server lain, tambahkan hanya bagian "siar" ke dalam servers.',
    config: (url, t) => json({ servers: { siar: { type: 'http', url, headers: auth(t) } } }) },
  { id: 'other', label: 'Aplikasi lain', where: 'Tempel di pengaturan MCP aplikasi itu', note: 'Aplikasinya harus mendukung MCP lewat HTTP dengan header sendiri. Nama kolomnya bisa berbeda.',
    config: (url, t) => json({ mcpServers: { siar: { type: 'http', url, headers: auth(t) } } }) },
]
