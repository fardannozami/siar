package httpapi

import (
	"fmt"
	"testing"
)

func TestLimiterBounded(t *testing.T) {
	var l limiter
	for i := range maxLimiterKeys * 3 {
		l.allow(map[string]int{fmt.Sprint(i): 1})
	}
	if len(l.hits) > maxLimiterKeys {
		t.Fatalf("pembatas menyimpan %d kunci", len(l.hits))
	}
	if l.allow(map[string]int{"a": 1}); l.allow(map[string]int{"a": 1}) {
		t.Fatal("batas tidak berlaku")
	}
}
