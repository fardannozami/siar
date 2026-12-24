package worker

import "testing"

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		mode, keyword, text string
		want                bool
	}{
		{"word", "link", "Minta LINK dong kak!", true},
		{"word", "link", "cek linkedin saya", false},
		{"word", "link", "linkedin, tapi mana link?", true},
		{"word", "mau dong", "aku MAU DONG kak", true},
		{"word", "🔥", "keren🔥🔥", true},
		{"word", "é", "café", false},
		{"exact", "link", " Link! ", true},
		{"exact", "link", "minta link", false},
		{"exact", "🔥", "🔥", true},
		{"exact", "!", "", false},
		{"any", "", "apa saja", true},
	} {
		if got := Matches(c.mode, []string{"lain", c.keyword}, c.text); got != c.want {
			t.Errorf("%s %q di %q = %v", c.mode, c.keyword, c.text, got)
		}
	}
}
