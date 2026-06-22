package stats

import (
	"context"
	"os"
	"testing"
	"time"

	"line-bunseki/internal/parse"
	"line-bunseki/internal/store"
)

func db(t *testing.T) (*store.Store, *time.Location) {
	t.Helper()
	f, err := os.Open("../../testdata/sample_ios.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	loc := time.UTC
	res, err := parse.Parse(f, loc)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Import(context.Background(), res); err != nil {
		t.Fatal(err)
	}
	return s, loc
}

func TestSummaryShares(t *testing.T) {
	s, loc := db(t)
	sum, err := BuildSummary(context.Background(), s.DB(), loc, "花子")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 20 {
		t.Errorf("total = %d, want 20", sum.Total)
	}
	if len(sum.Senders) != 2 {
		t.Fatalf("senders = %d, want 2", len(sum.Senders))
	}
	if sum.ActiveDays != 3 {
		t.Errorf("active days = %d, want 3", sum.ActiveDays)
	}
}

func TestDynamics(t *testing.T) {
	s, loc := db(t)
	d, err := BuildDynamics(context.Background(), s.DB(), loc)
	if err != nil {
		t.Fatal(err)
	}
	if d.Starts["花子"] != 3 || d.Starts["太郎"] != 1 {
		t.Errorf("starts = %v, want 花子:3 太郎:1", d.Starts)
	}
	if d.Ends["太郎"] != 4 {
		t.Errorf("ends[太郎] = %d, want 4", d.Ends["太郎"])
	}
	if d.LongestStreak != 3 {
		t.Errorf("longest streak = %d, want 3", d.LongestStreak)
	}
	if d.ReplyMedianSecs["花子"] != 60 {
		t.Errorf("花子 reply median = %d, want 60", d.ReplyMedianSecs["花子"])
	}
}

func TestHighlights(t *testing.T) {
	s, loc := db(t)
	h, err := BuildHighlights(context.Background(), s.DB(), loc, time.Date(2026, 6, 21, 0, 0, 0, 0, loc))
	if err != nil {
		t.Fatal(err)
	}
	if h.FirstMessage == nil || h.FirstMessage.Sender != "太郎" {
		t.Errorf("first message sender = %v, want 太郎", h.FirstMessage)
	}
	// 🎄🌙 each appear once → present in emoji list
	if len(h.TopEmoji) == 0 {
		t.Error("expected some emoji")
	}
}
