package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fardannozami/siar/internal/ai"
	"github.com/fardannozami/siar/internal/provider"
	"github.com/fardannozami/siar/internal/store"
)

const (
	// Instagram membatasi 750 DM balasan per jam per akun.
	maxRepliesPerCheck = 10
	maxReplyAttempts   = 5
	// DM ke penulis komentar hanya diterima dalam 7 hari.
	ReplyWindow = 7*24*time.Hour - time.Hour
	// Pagar biaya: banjir komentar tidak boleh menghabiskan saldo AI.
	maxAIPerDay = 200
	// Jedanya bertambah semenit tiap kali, jadi 50 kali kira-kira sehari: cukup sampai kuota harian pulih.
	maxQuotaAttempts = 50
	fullSweep        = 30 // tiap sekian putaran, semua post diperiksa walau jumlah komentarnya tetap
)

// replyState mengingat hasil putaran sebelumnya agar panggilan API hemat.
type replyState struct {
	seen  map[string]int       // kanal|post -> jumlah komentar saat terakhir diperiksa
	notes map[string]string    // kanal -> peringatan yang tetap berlaku
	round map[string]int       // kanal -> berapa kali sudah diperiksa
	next  map[string]time.Time // kanal -> paling cepat diperiksa lagi
}

// replies memeriksa komentar baru secara berkala. Polling dipakai, bukan
// webhook, supaya tidak perlu pengaturan tambahan di portal Meta.
func (w *Worker) replies(ctx context.Context) {
	if w.ReplyInterval <= 0 {
		return
	}
	st := replyState{map[string]int{}, map[string]string{}, map[string]int{}, map[string]time.Time{}}
	t := time.NewTicker(w.ReplyInterval)
	defer t.Stop()
	for {
		if err := w.Store.ExpireReplies(ctx); err != nil && ctx.Err() == nil {
			slog.Error("gagal menandai balasan yang terhenti", "err", err)
		}
		cs, err := w.Store.ReplyChannels(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("gagal membaca aturan balasan", "err", err)
		}
		for _, c := range cs {
			if ctx.Err() != nil {
				return
			}
			if time.Now().Before(st.next[c.ID]) {
				continue
			}
			if st.round[c.ID]%fullSweep == 0 {
				maps.DeleteFunc(st.seen, func(k string, _ int) bool { return strings.HasPrefix(k, c.ID+"|") })
				delete(st.notes, c.ID)
			}
			st.round[c.ID]++
			w.replyChannel(ctx, c, st)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (w *Worker) replyChannel(ctx context.Context, c store.ReplyChannel, st replyState) {
	err := w.checkComments(ctx, c, st)
	note := st.notes[c.ID]
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		slog.Warn("gagal memeriksa komentar", "channel", c.ID, "err", err)
		note = err.Error()
		if provider.KindOf(err) == provider.Auth {
			if err := w.Store.MarkNeedsReconnect(ctx, c.ID); err != nil {
				slog.Error("gagal menandai kanal", "channel", c.ID, "err", err)
			}
		}
	}
	if err := w.Store.MarkReplyCheck(ctx, c.ID, note); err != nil && ctx.Err() == nil {
		slog.Error("gagal menyimpan status balasan", "channel", c.ID, "err", err)
	}
}

func (w *Worker) checkComments(ctx context.Context, c store.ReplyChannel, st replyState) error {
	p, ok := w.Providers.Get(c.Provider)
	r, can := provider.Supported[provider.Replier](p, c.AccountID)
	if !ok || !can {
		return &provider.Error{Kind: provider.Permanent, Msg: "Akun ini belum mendukung balasan otomatis"}
	}
	st.next[c.ID] = time.Now().Add(r.ReplyLimits().Every)
	token, err := w.Store.FreshToken(ctx, c.ID, p, false)
	if err != nil {
		return err
	}
	recent, err := r.RecentMedia(ctx, token)
	if err != nil {
		return err
	}
	for _, rule := range c.Rules { // post lama yang ditunjuk aturan tetap diperiksa
		if rule.MediaID != "" && !hasMedia(recent, rule.MediaID) {
			recent = append(recent, provider.MediaItem{ID: rule.MediaID, Comments: provider.UnknownCount})
		}
	}
	writer, err := Writer(ctx, w.Store, c.UserID, w.AILocal)
	if err != nil {
		return err
	}
	send := func(j store.ReplyJob) {
		for _, m := range recent {
			if m.ID == j.MediaID {
				j.Caption = m.Caption
			}
		}
		if !w.compose(ctx, c, writer, r, token, &j) {
			return
		}
		if j.AI && !j.AutoSend { // termasuk percobaan ulang dari aturan yang baru diubah ke mode persetujuan
			w.hold(ctx, j)
		} else {
			SendReply(ctx, w.Store, r, token, c.AccountID, j, true)
		}
	}

	budget := maxRepliesPerCheck
	retries, err := w.Store.ClaimReplyRetries(ctx, c.ID, budget)
	if err != nil {
		return err
	}
	for _, j := range retries {
		send(j)
		budget--
	}

	used, err := w.Store.AIRepliesToday(ctx, c.ID)
	if err != nil {
		return err
	}
	aiLeft, blocked := maxAIPerDay-used, ""
	var failed error
	readable := false
	for _, m := range recent {
		rules, since := rulesFor(c.Rules, m.ID)
		key := c.ID + "|" + m.ID
		if n, ok := st.seen[key]; len(rules) == 0 || m.Comments == 0 || (ok && n == m.Comments && n >= 0) {
			continue
		}
		comments, err := r.Comments(ctx, token, m.ID, since)
		if err != nil {
			if provider.KindOf(err) == provider.Auth || ctx.Err() != nil {
				return err
			}
			failed = err // satu post bermasalah (mis. sudah dihapus) tidak menghentikan yang lain
			continue
		}
		if len(comments) == 0 && m.Comments > 0 {
			st.notes[c.ID] = HiddenNote(p, m.Comments)
		}
		if len(comments) > 0 {
			readable = true
		}
		done := true
		for i := len(comments) - 1; i >= 0; i-- { // yang lebih dulu berkomentar dibalas lebih dulu
			cm := comments[i]
			if cm.UserID == c.AccountID || strings.EqualFold(cm.Username, c.Username) && c.Username != "" {
				continue
			}
			rule, ok := pick(rules, cm)
			if !ok {
				continue
			}
			if budget == 0 || ctx.Err() != nil {
				done = false
				break
			}
			if rule.AI && (writer == nil || aiLeft <= 0) { // dibiarkan tanpa dicatat supaya bisa dibalas nanti
				blocked, done = fmt.Sprintf("Batas %d balasan AI per hari tercapai. Komentar lain dibalas setelah kuotanya tersedia lagi.", maxAIPerDay), false
				if writer == nil {
					blocked = "Balasan AI belum bisa dipakai karena layanan AI-nya belum diatur. Buka Balasan AI untuk mengisinya."
				}
				continue
			}
			author := cm.Username
			if author == "" {
				author = cm.UserID
			}
			j, err := w.Store.ClaimComment(ctx, rule, m.ID, cm.ID, author, cm.Text)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if rule.AI {
				aiLeft--
			}
			send(j)
			budget--
		}
		if done {
			st.seen[key] = m.Comments
		}
	}
	if readable { // komentar terbaca, jadi yang kosong hanya disaring atau dihapus
		delete(st.notes, c.ID)
	}
	if blocked != "" {
		st.notes[c.ID] = blocked
	}
	return failed
}

// hold menyimpan balasan sebagai draf untuk disetujui pengguna di dashboard.
func (w *Worker) hold(ctx context.Context, j store.ReplyJob) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := w.Store.HoldReply(ctx, j); err != nil {
		slog.Error("gagal menyimpan draf balasan", "comment", j.CommentID, "err", err)
	}
}

// Compose menulis balasan untuk satu komentar. text kosong berarti dilewati karena reason.
func Compose(ctx context.Context, writer *ai.Client, r provider.Replier, p store.Persona, cm ai.Comment) (text, reason string, err error) {
	author := cm.Author
	if strings.Contains(author, ":") { // URN, bukan nama
		cm.Author = ""
	}
	d, err := writer.Reply(ctx, p, cm)
	if err != nil || d.Text == "" {
		return "", d.Reason, err
	}
	text = strings.ReplaceAll(d.Text, "{username}", mention(author))
	if utf8.RuneCountInString(text) > r.ReplyLimits().Text {
		return "", "Balasan AI terlalu panjang", nil
	}
	return text, "", nil
}

// compose meminta AI menulis balasan untuk j. Hasil false berarti tidak ada yang
// perlu dikirim sekarang dan statusnya sudah dicatat.
func (w *Worker) compose(ctx context.Context, c store.ReplyChannel, writer *ai.Client, r provider.Replier, t provider.Token, j *store.ReplyJob) bool {
	if !j.AI || j.Replied || j.ReplyText != "" {
		return true
	}
	var text, reason string
	err := errors.New("Layanan AI belum diatur")
	if writer != nil {
		var p store.Persona
		if p, err = PersonaFor(ctx, w.Store, writer, r, t, c.ID, c.Username); err == nil {
			text, reason, err = Compose(ctx, writer, r, p, ai.Comment{Author: j.Author, Text: j.Comment, Caption: j.Caption})
		}
	}
	status, msg := "skipped", reason
	switch {
	case err != nil:
		j.Attempts++
		status, msg = "retry", err.Error()
		if ctx.Err() != nil { // server berhenti, bukan kegagalan AI
			j.Attempts--
			msg = ""
		} else if e, ok := errors.AsType[*ai.Error](err); j.Attempts >= maxReplyAttempts && !(ok && e.Limited() && j.Attempts < maxQuotaAttempts) {
			status = "failed"
		}
	case text != "":
		j.ReplyText = text
		return true
	case j.DMText != "" && !j.DMSent:
		j.Note = "AI tidak menulis balasan: " + reason
		return true // komentarnya dilewati, DM dari aturan tetap dikirim
	}
	sctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := w.Store.SaveReply(sctx, *j, status, msg); err != nil {
		slog.Error("gagal menyimpan hasil balasan", "comment", j.CommentID, "err", err)
	}
	return false
}

// HiddenNote menjelaskan komentar yang dihitung platform tetapi tidak dibagikan ke aplikasi.
func HiddenNote(p provider.Provider, n int) string {
	why := "Mungkin komentarnya ditahan untuk ditinjau atau sudah dihapus."
	if p.ID() == "instagram" {
		why = "Selama aplikasi Meta belum disetujui, komentar dari akun yang bukan penguji mungkin tidak terlihat."
	}
	return fmt.Sprintf("%s melaporkan %d komentar di sebuah post, tetapi tidak membagikan isinya. %s", p.Name(), n, why)
}

// SendReply mengirim balasan komentar lalu DM dan mencatat hasilnya. Yang sudah
// terkirim tidak diulang. retry menentukan apakah penolakan sementara dicoba lagi nanti.
func SendReply(ctx context.Context, st *store.Store, r provider.Replier, t provider.Token, accountID string, j store.ReplyJob, retry bool) (_ store.ReplyJob, status, msg string) {
	// Diselesaikan walau server sedang berhenti, supaya hasilnya tercatat.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), drainTime-5*time.Second)
	defer cancel()
	j.Attempts++
	name := strings.NewReplacer("{username}", mention(j.Author))
	var errs []error
	if n := len(j.CommentReplies); n > 0 && j.ReplyText == "" {
		j.ReplyText = name.Replace(j.CommentReplies[rand.N(n)])
	}
	if j.ReplyText != "" && !j.Replied {
		if err := r.ReplyComment(ctx, t, j.CommentID, j.ReplyText); err != nil {
			errs = append(errs, fmt.Errorf("balasan komentar: %w", err))
		} else {
			j.Replied = true
		}
	}
	if j.DMText != "" && !j.DMSent {
		if m, ok := r.(provider.Messenger); !ok {
			errs = append(errs, &provider.Error{Kind: provider.Permanent, NotSent: true, Msg: "DM: platform ini tidak menyediakannya untuk aplikasi"})
		} else if err := m.DirectMessage(ctx, t, accountID, j.CommentID, name.Replace(j.DMText)); err != nil {
			errs = append(errs, fmt.Errorf("DM: %w", err))
		} else {
			j.DMSent = true
		}
	}
	status = "sent"
	if len(errs) > 0 {
		status, msg = "retry", strings.ReplaceAll(errors.Join(errs...).Error(), "\n", "; ")
		for _, err := range errs {
			if !provider.Undelivered(err) {
				status = "uncertain" // mungkin sudah terkirim; mengulang berisiko ganda
				break
			}
			if !retry || provider.KindOf(err) != provider.Transient || j.Attempts >= maxReplyAttempts {
				status = "failed"
			}
		}
		slog.Warn("balasan gagal", "account", accountID, "comment", j.CommentID, "status", status, "err", msg)
	} else {
		slog.Info("balasan terkirim", "account", accountID, "comment", j.CommentID)
	}
	sctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := st.SaveReply(sctx, j, status, msg); err != nil {
		slog.Error("gagal menyimpan hasil balasan", "comment", j.CommentID, "err", err)
	}
	return j, status, msg
}

func mention(author string) string {
	if author == "" || strings.Trim(author, "0123456789") == "" || strings.Contains(author, ":") { // hanya ID, bukan username
		return "kak"
	}
	return "@" + author
}

func hasMedia(ms []provider.MediaItem, id string) bool {
	for _, m := range ms {
		if m.ID == id {
			return true
		}
	}
	return false
}

func rulesFor(all []store.AutoReply, mediaID string) (rules []store.AutoReply, since time.Time) {
	for _, r := range all {
		if r.MediaID == "" || r.MediaID == mediaID {
			rules = append(rules, r)
			if since.IsZero() || r.ActiveSince.Before(since) {
				since = r.ActiveSince
			}
		}
	}
	return rules, since
}

func pick(rules []store.AutoReply, c provider.Comment) (store.AutoReply, bool) {
	if time.Since(c.CreatedAt) > ReplyWindow {
		return store.AutoReply{}, false
	}
	for _, r := range rules {
		if !c.CreatedAt.Before(r.ActiveSince) && Matches(r.Match, r.Keywords, c.Text) {
			return r, true
		}
	}
	return store.AutoReply{}, false
}

// Matches memeriksa komentar terhadap kata kunci tanpa membedakan huruf besar.
func Matches(mode string, keywords []string, text string) bool {
	if mode == "any" {
		return true
	}
	text = strings.ToLower(text)
	for _, k := range keywords {
		k = strings.ToLower(k)
		if mode == "exact" {
			trim := func(s string) string {
				return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
			}
			if strings.TrimSpace(text) == k || trim(text) != "" && trim(text) == trim(k) {
				return true
			}
		} else if hasWord(text, k) {
			return true
		}
	}
	return false
}

// hasWord mencari k sebagai kata utuh, jadi "link" tidak cocok dengan "linkedin".
func hasWord(text, k string) bool {
	if k == "" {
		return false
	}
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(k)
	last, _ := utf8.DecodeLastRuneInString(k)
	for off := 0; ; {
		i := strings.Index(text[off:], k)
		if i < 0 {
			return false
		}
		i += off
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(k):])
		if !(letter(first) && letter(before)) && !(letter(last) && letter(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		off = i + size
	}
}
