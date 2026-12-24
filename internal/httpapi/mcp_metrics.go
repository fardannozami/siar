package httpapi

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

// settleTime: angka post masih naik cepat dan data platform bisa terlambat 48 jam.
const settleTime = 48 * time.Hour

var postMetricNames = []string{"views", "reach", "likes", "comments", "saves", "shares", "interactions", "engagement_rate",
	"avg_watch_seconds", "total_watch_seconds", "skip_rate", "follows", "profile_visits", "reposts", "quotes", "avg_view_percent", "clicks"}

var postFormats = []string{"reel", "feed", "thread", "video", "post"}

type (
	measuredView struct {
		ID        string             `json:"media_id"`
		Format    string             `json:"format" jsonschema:"Instagram: reel atau feed (foto dan carousel); Threads: thread; YouTube (termasuk Shorts) dan TikTok: video; LinkedIn: post"`
		Caption   string             `json:"caption"`
		URL       string             `json:"url,omitempty"`
		CreatedAt string             `json:"created_at"`
		Weekday   string             `json:"weekday"`
		Fresh     bool               `json:"fresh,omitempty" jsonschema:"true bila umurnya di bawah 48 jam; angkanya masih naik dan belum adil dibandingkan"`
		Metrics   provider.Metrics   `json:"metrics" jsonschema:"angka sejak terbit. di LinkedIn, interactions termasuk klik. engagement_rate = interactions dibagi reach (atau dibagi views di platform yang tidak memberi reach), dalam persen; jangan membandingkannya antarplatform; skip_rate = persen penonton yang melewati 3 detik pertama reel, makin kecil makin baik; avg_view_percent = rata-rata bagian video yang ditonton. Metrik yang tidak ada berarti tidak disediakan untuk jenis post itu, bukan nol"`
		VsTypical map[string]float64 `json:"vs_typical,omitempty" jsonschema:"nilai dibagi median post sejenis di akun ini; 2 = dua kali biasanya, 0.5 = setengahnya"`
	}
	typicalView struct {
		Posts  int              `json:"posts" jsonschema:"jumlah post yang dihitung; bila sedikit, perbandingannya lemah"`
		Median provider.Metrics `json:"median"`
	}
	postMetricsIn struct {
		ChannelID string `json:"channel_id"`
		MediaID   string `json:"media_id" jsonschema:"dari list_platform_posts atau compare_posts, bukan ID post Siar"`
	}
	postMetricsOut struct {
		Post    measuredView `json:"post"`
		Typical *typicalView `json:"typical,omitempty" jsonschema:"median post lain yang sejenis, umur minimal 48 jam"`
	}
	compareIn struct {
		ChannelID string `json:"channel_id"`
		Metric    string `json:"metric,omitempty" jsonschema:"dasar urutan: views (bawaan), reach, likes, comments, saves, shares, interactions, engagement_rate, avg_watch_seconds, total_watch_seconds, skip_rate, follows, profile_visits, reposts, quotes, avg_view_percent, atau clicks. Yang tersedia berbeda per platform"`
		Order     string `json:"order,omitempty" jsonschema:"desc (bawaan) atau asc"`
		Format    string `json:"format,omitempty" jsonschema:"reel, feed, thread, video, atau post; kosong = semua"`
		Since     string `json:"since,omitempty" jsonschema:"RFC 3339; hanya post sejak waktu ini"`
		Limit     int    `json:"limit,omitempty" jsonschema:"bawaan 20, maksimal 50"`
	}
	compareOut struct {
		Posts    []measuredView         `json:"posts"`
		Typical  map[string]typicalView `json:"typical" jsonschema:"median per jenis post, dari semua post yang diperiksa dengan umur minimal 48 jam"`
		Examined int                    `json:"examined" jsonschema:"jumlah post terbaru yang diperiksa, maksimal 50"`
		Oldest   string                 `json:"oldest,omitempty" jsonschema:"waktu terbit post tertua yang diperiksa; post sebelum ini tidak ikut dihitung"`
	}
	accountIn struct {
		ChannelID string `json:"channel_id"`
		From      string `json:"from,omitempty" jsonschema:"RFC 3339; bawaan 30 hari sebelum to"`
		To        string `json:"to,omitempty" jsonschema:"RFC 3339; bawaan sekarang"`
	}
	accountOut struct {
		From      string           `json:"from"`
		To        string           `json:"to"`
		Followers int              `json:"followers" jsonschema:"jumlah pengikut saat ini"`
		Metrics   provider.Metrics `json:"metrics" jsonschema:"di Instagram mencakup semua konten termasuk story dan iklan. profile_views = kunjungan profil (Threads). reach dan accounts_engaged menghitung akun unik dan berupa perkiraan. lost_followers = berhenti mengikuti atau menutup akunnya"`
		Previous  provider.Metrics `json:"previous" jsonschema:"rentang sepanjang itu tepat sebelumnya"`
		ChangePct provider.Metrics `json:"change_percent" jsonschema:"perubahan terhadap previous"`
		Note      string           `json:"note,omitempty"`
	}
)

func (s *Server) metricTools(srv *toolbox, u store.User) {
	yes := true
	fetch := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &yes}

	tool(srv, "get_post_metrics", "Metrik satu post di platform (tayangan, interaksi, serta jangkauan dan waktu tonton bila tersedia) dibandingkan dengan post lain yang sejenis di akun yang sama.", fetch,
		func(ctx context.Context, in postMetricsIn) (out postMetricsOut, err error) {
			if in.MediaID == "" {
				return out, fail(http.StatusUnprocessableEntity, "media_id wajib diisi")
			}
			an, token, err := s.analyst(ctx, u, in.ChannelID)
			if err != nil {
				return out, err
			}
			p, err := an.PostMetrics(ctx, token, in.MediaID)
			if err != nil {
				return out, err
			}
			all, err := an.RecentMetrics(ctx, token)
			if err != nil {
				return out, err
			}
			all = slices.DeleteFunc(all, func(o provider.PostMetrics) bool { return o.ID == p.ID })
			out.Post = measured(p)
			if t, ok := typical(all)[p.Format]; ok {
				out.Typical, out.Post.VsTypical = &t, map[string]float64{}
				for k := range p.Metrics {
					addRatio(out.Post.VsTypical, k, p.Metrics, t)
				}
			}
			return out, nil
		})
	tool(srv, "compare_posts", "Urutkan post terbaru di satu akun menurut satu metrik, lengkap dengan semua metriknya dan median per jenis post. Pakai ini untuk mencari post terbaik atau terburuk dan polanya.", fetch,
		func(ctx context.Context, in compareIn) (out compareOut, err error) {
			in.Metric, in.Order = cmp.Or(in.Metric, "views"), cmp.Or(in.Order, "desc")
			msg := ""
			switch {
			case !slices.Contains(postMetricNames, in.Metric):
				msg = "metric harus salah satu dari " + strings.Join(postMetricNames, ", ")
			case in.Order != "desc" && in.Order != "asc":
				msg = "order harus desc atau asc"
			case in.Format != "" && !slices.Contains(postFormats, in.Format):
				msg = "format harus salah satu dari " + strings.Join(postFormats, ", ")
			}
			if msg != "" {
				return out, fail(http.StatusUnprocessableEntity, msg)
			}
			since, err := when(in.Since, time.Time{})
			if err != nil {
				return out, err
			}
			an, token, err := s.analyst(ctx, u, in.ChannelID)
			if err != nil {
				return out, err
			}
			all, err := an.RecentMetrics(ctx, token)
			if err != nil {
				return out, err
			}
			out.Posts, out.Typical, out.Examined = []measuredView{}, typical(all), len(all)
			if len(all) > 0 {
				out.Oldest = all[len(all)-1].CreatedAt.Local().Format(time.RFC3339)
			}
			all = slices.DeleteFunc(all, func(p provider.PostMetrics) bool {
				_, ok := p.Metrics[in.Metric]
				return !ok || p.CreatedAt.Before(since) || in.Format != "" && p.Format != in.Format
			})
			slices.SortStableFunc(all, func(a, b provider.PostMetrics) int {
				c := cmp.Compare(a.Metrics[in.Metric], b.Metrics[in.Metric])
				if in.Order == "desc" {
					return -c
				}
				return c
			})
			if in.Limit <= 0 {
				in.Limit = 20
			}
			for _, p := range all[:min(in.Limit, len(all))] {
				v := measured(p)
				v.Caption = shorten(v.Caption, 200)
				if t, ok := out.Typical[p.Format]; ok {
					v.VsTypical = map[string]float64{}
					addRatio(v.VsTypical, in.Metric, p.Metrics, t)
				}
				out.Posts = append(out.Posts, v)
			}
			return out, nil
		})
	tool(srv, "get_account_metrics", "Metrik seluruh akun dalam rentang waktu, dibandingkan dengan rentang sebelumnya: tayangan, interaksi, pengikut, dan lainnya sesuai platformnya. Data bisa terlambat sampai 48 jam.", fetch,
		func(ctx context.Context, in accountIn) (out accountOut, err error) {
			now := time.Now()
			to, err := when(in.To, now)
			if err != nil {
				return out, err
			}
			if to.After(now) {
				to = now
			}
			from, err := when(in.From, to.AddDate(0, 0, -30))
			if err != nil {
				return out, err
			}
			if d := to.Sub(from); d < 24*time.Hour || d > 366*24*time.Hour {
				return out, fail(http.StatusUnprocessableEntity, "rentang waktu harus antara 1 hari dan 1 tahun, dan tidak di masa depan")
			}
			an, token, err := s.analyst(ctx, u, in.ChannelID)
			if err != nil {
				return out, err
			}
			out.From, out.To = from.Local().Format(time.RFC3339), to.Local().Format(time.RFC3339)
			out.Metrics, err = an.AccountMetrics(ctx, token, from, to)
			if errors.Is(err, provider.ErrNoPeriod) {
				out.Metrics, out.Previous, out.ChangePct = provider.Metrics{}, provider.Metrics{}, provider.Metrics{}
				out.Note = "Platform ini hanya memberi jumlah pengikut saat ini, tanpa angka per rentang waktu. Pakai compare_posts untuk angka tiap post."
				out.Followers, err = an.Followers(ctx, token)
				return out, err
			}
			if err != nil {
				return out, err
			}
			// Batasnya inklusif, jadi rentang sebelumnya berhenti sedetik lebih awal.
			if out.Previous, err = an.AccountMetrics(ctx, token, from.Add(from.Sub(to)), from.Add(-time.Second)); err != nil {
				return out, err
			}
			out.ChangePct = provider.Metrics{}
			for k, v := range out.Metrics {
				if old := out.Previous[k]; old > 0 {
					out.ChangePct[k] = round2((v - old) / old * 100)
				}
			}
			out.Followers, err = an.Followers(ctx, token)
			return out, err
		})
}

// analyst menyiapkan kanal yang metriknya boleh dibaca.
func (s *Server) analyst(ctx context.Context, u store.User, id string) (provider.Analyst, provider.Token, error) {
	c, err := s.Store.GetChannel(ctx, u.ID, id)
	if err != nil {
		return nil, provider.Token{}, err
	}
	p, _ := s.Providers.Get(c.Provider)
	an, ok := provider.Supported[provider.Analyst](p, c.AccountID)
	if !ok {
		return nil, provider.Token{}, fail(http.StatusBadRequest, "metrik belum tersedia untuk akun ini")
	}
	if !an.CanMeasure(c.Scopes) {
		link := s.Config.PublicURL + "/api/oauth/" + c.Provider + "/start?metrics=1"
		if s.replyAccess(c) == "ready" {
			link += "&replies=1"
		}
		return nil, provider.Token{}, fail(http.StatusUnprocessableEntity, "akun ini belum memberi izin membaca metrik; minta pengguna membuka "+link)
	}
	t, err := s.Store.FreshToken(ctx, c.ID, p, false)
	return an, t, err
}

func (s *Server) metricAccess(c store.Channel) string {
	p, _ := s.Providers.Get(c.Provider)
	an, ok := provider.Supported[provider.Analyst](p, c.AccountID)
	switch {
	case !ok:
		return ""
	case an.CanMeasure(c.Scopes):
		return "ready"
	}
	return "needs_permission"
}

var weekdays = [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}

func measured(p provider.PostMetrics) measuredView {
	at := p.CreatedAt.Local()
	return measuredView{ID: p.ID, Format: p.Format, Caption: p.Caption, URL: p.URL, CreatedAt: at.Format(time.RFC3339),
		Weekday: weekdays[at.Weekday()], Fresh: time.Since(at) < settleTime, Metrics: p.Metrics}
}

// typical menghitung median per jenis post. Median dipakai karena satu post
// viral membuat rata-rata menyesatkan.
func typical(ps []provider.PostMetrics) map[string]typicalView {
	values, count := map[string]map[string][]float64{}, map[string]int{}
	for _, p := range ps {
		if time.Since(p.CreatedAt) < settleTime {
			continue
		}
		if values[p.Format] == nil {
			values[p.Format] = map[string][]float64{}
		}
		count[p.Format]++
		for k, v := range p.Metrics {
			values[p.Format][k] = append(values[p.Format][k], v)
		}
	}
	out := map[string]typicalView{}
	for f, ms := range values {
		t := typicalView{count[f], provider.Metrics{}}
		for k, v := range ms {
			slices.Sort(v)
			t.Median[k] = round2((v[(len(v)-1)/2] + v[len(v)/2]) / 2)
		}
		out[f] = t
	}
	return out
}

func addRatio(to map[string]float64, k string, m provider.Metrics, t typicalView) {
	if t.Median[k] > 0 {
		to[k] = round2(m[k] / t.Median[k])
	}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
