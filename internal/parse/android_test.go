package parse

import (
	"os"
	"testing"
	"time"
)

func loadAndroid(t *testing.T) *Result {
	t.Helper()
	f, err := os.Open("../../testdata/sample_android.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := Parse(f, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// The space-separated (Android) dialect: no header, dotted dates with weekday
// words, space field separators, bare media markers, glued system events.
func TestSpaceDialect(t *testing.T) {
	res := loadAndroid(t)

	// 10 timestamped lines; the 2-line message counts once.
	if got := len(res.Messages); got != 10 {
		t.Fatalf("messages = %d, want 10", got)
	}

	kinds := map[Kind]int{}
	var multiline string
	for _, m := range res.Messages {
		kinds[m.Kind]++
		if m.Sender == "azuki" && m.Time.Hour() == 0 && m.Time.Minute() == 42 && m.Kind == KindText {
			multiline = m.Body
		}
	}
	want := map[Kind]int{KindPhoto: 1, KindSticker: 1, KindVideo: 1, KindUnsent: 1, KindMissedCall: 1}
	for k, n := range want {
		if kinds[k] != n {
			t.Errorf("kind %s = %d, want %d", k, kinds[k], n)
		}
	}

	if multiline != "笑笑笑笑\n絵馬に合格って書いたやつみたい笑" {
		t.Errorf("multi-line join = %q", multiline)
	}

	// sender recovered from "azukiがメッセージの送信を取り消しました"
	var foundUnsent bool
	for _, m := range res.Messages {
		if m.Kind == KindUnsent {
			foundUnsent = true
			if m.Sender != "azuki" {
				t.Errorf("unsent sender = %q, want azuki", m.Sender)
			}
		}
	}
	if !foundUnsent {
		t.Error("no unsent message detected")
	}

	// space-dialect bodies must not contain a literal sender token
	for _, m := range res.Messages {
		if m.Sender == "あゆ" && m.HasURL && m.Body != "これ見て https://example.com" {
			t.Errorf("url body = %q", m.Body)
		}
	}
}
