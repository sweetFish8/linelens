package store

import (
	"context"
	"os"
	"testing"
	"time"

	"line-bunseki/internal/parse"
)

func loaded(t *testing.T) *Store {
	t.Helper()
	f, err := os.Open("../../testdata/sample_ios.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	res, err := parse.Parse(f, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Import(context.Background(), res); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestImportCount(t *testing.T) {
	s := loaded(t)
	n, err := s.Count()
	if err != nil {
		t.Fatal(err)
	}
	if n != 20 {
		t.Errorf("count = %d, want 20", n)
	}
	conv, _ := s.Conversation()
	if conv != "花子" {
		t.Errorf("conversation = %q, want 花子", conv)
	}
}

func TestJapaneseFullTextSearch(t *testing.T) {
	s := loaded(t)
	// "おはよう" / "おはよ" appears; trigram must match inside Japanese runs.
	hits, err := s.Search(context.Background(), "おはよ", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("expected matches for おはよ, got none — trigram tokenizer not working")
	}
}

func TestShortQueryFallback(t *testing.T) {
	s := loaded(t)
	// 2 runes → below trigram minimum, must hit the LIKE fallback.
	hits, err := s.Search(context.Background(), "駅", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("expected LIKE fallback to find 駅")
	}
}
