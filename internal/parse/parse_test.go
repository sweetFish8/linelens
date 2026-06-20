package parse

import (
	"os"
	"testing"
	"time"
)

func loadSample(t *testing.T) *Result {
	t.Helper()
	f, err := os.Open("../../testdata/sample_ios.txt")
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

func TestConversationName(t *testing.T) {
	res := loadSample(t)
	if res.Conversation != "花子" {
		t.Errorf("conversation = %q, want 花子", res.Conversation)
	}
}

func TestMessageCount(t *testing.T) {
	res := loadSample(t)
	// 20 timestamped lines in the sample; the 3-line multi-line message counts once.
	if got := len(res.Messages); got != 20 {
		t.Errorf("messages = %d, want 20", got)
	}
}

func TestMultiLineJoin(t *testing.T) {
	res := loadSample(t)
	var found bool
	for _, m := range res.Messages {
		if m.Sender == "太郎" && m.Time.Hour() == 21 && m.Time.Minute() == 10 {
			found = true
			want := "駅着いた\n今から向かう\nちょっと待っててね"
			if m.Body != want {
				t.Errorf("multi-line body = %q, want %q", m.Body, want)
			}
		}
	}
	if !found {
		t.Error("21:10 message not found")
	}
}

func TestKinds(t *testing.T) {
	res := loadSample(t)
	counts := map[Kind]int{}
	for _, m := range res.Messages {
		counts[m.Kind]++
	}
	checks := map[Kind]int{
		KindSticker:    1,
		KindPhoto:      1,
		KindFile:       1,
		KindCall:       1,
		KindMissedCall: 1,
		KindUnsent:     1,
	}
	for k, want := range checks {
		if counts[k] != want {
			t.Errorf("kind %s = %d, want %d", k, counts[k], want)
		}
	}
}

func TestCallDuration(t *testing.T) {
	res := loadSample(t)
	for _, m := range res.Messages {
		if m.Kind == KindCall {
			if m.Duration != 42*60+13 {
				t.Errorf("call duration = %d, want %d", m.Duration, 42*60+13)
			}
		}
	}
}

func TestURLDetection(t *testing.T) {
	res := loadSample(t)
	var urls int
	for _, m := range res.Messages {
		if m.HasURL {
			urls++
		}
	}
	if urls != 1 {
		t.Errorf("url messages = %d, want 1", urls)
	}
}
