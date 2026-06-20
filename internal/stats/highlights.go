package stats

import (
	"context"
	"database/sql"
	"sort"
	"time"
)

type Highlights struct {
	FirstMessage *MessageView `json:"first_message"`
	BusiestDay   *DayCount    `json:"busiest_day"`
	TopEmoji     []Count      `json:"top_emoji"`
	TopPhrases   []Count      `json:"top_phrases"`
	OnThisDay    []MessageView `json:"on_this_day"`
}

type MessageView struct {
	TS     int64  `json:"ts"`
	Sender string `json:"sender"`
	Body   string `json:"body"`
}

type DayCount struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

type Count struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// BuildHighlights computes the "fun" stats. now is the reference for the
// "on this day" panel (pass the real current time; tests can pin it).
func BuildHighlights(ctx context.Context, db *sql.DB, loc *time.Location, now time.Time) (*Highlights, error) {
	recs, err := load(ctx, db, loc)
	if err != nil {
		return nil, err
	}
	h := &Highlights{}
	if len(recs) == 0 {
		return h, nil
	}

	first := recs[0]
	h.FirstMessage = &MessageView{TS: first.ts.Unix(), Sender: first.sender, Body: first.body}

	dayCounts := map[string]int{}
	emoji := map[string]int{}
	phrases := map[string]int{}
	nowM, nowD := now.Month(), now.Day()

	for _, r := range recs {
		dayCounts[r.ts.Format("2006-01-02")]++

		for _, e := range extractEmoji(r.body) {
			emoji[e]++
		}
		// repeated short text lines become "catchphrases"
		if r.kind == "text" {
			n := len([]rune(r.body))
			if n >= 1 && n <= 20 {
				phrases[r.body]++
			}
		}
		if r.ts.Month() == nowM && r.ts.Day() == nowD && r.ts.Year() != now.Year() {
			h.OnThisDay = append(h.OnThisDay, MessageView{TS: r.ts.Unix(), Sender: r.sender, Body: r.body})
		}
	}

	// busiest day
	bestDay, bestN := "", -1
	for day, n := range dayCounts {
		if n > bestN {
			bestN, bestDay = n, day
		}
	}
	h.BusiestDay = &DayCount{Day: bestDay, Count: bestN}

	h.TopEmoji = topN(emoji, 10, 1)
	h.TopPhrases = topN(phrases, 10, 3) // only phrases said >=3 times
	return h, nil
}

func topN(m map[string]int, n, minCount int) []Count {
	var cs []Count
	for k, v := range m {
		if v >= minCount {
			cs = append(cs, Count{Key: k, Count: v})
		}
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Count != cs[j].Count {
			return cs[i].Count > cs[j].Count
		}
		return cs[i].Key < cs[j].Key
	})
	if len(cs) > n {
		cs = cs[:n]
	}
	return cs
}

// extractEmoji returns emoji-like runes found in s. It covers the common
// pictographic blocks plus a few standalone symbols; it intentionally skips
// CJK and ASCII so it won't flag ordinary Japanese text.
func extractEmoji(s string) []string {
	var out []string
	for _, r := range s {
		if isEmoji(r) {
			out = append(out, string(r))
		}
	}
	return out
}

func isEmoji(r rune) bool {
	switch {
	case r >= 0x1F300 && r <= 0x1FAFF: // pictographs, emoticons, transport, symbols, supplemental
		return true
	case r >= 0x2600 && r <= 0x27BF: // misc symbols + dingbats
		return true
	case r == 0x2764: // ❤
		return true
	case r >= 0x1F1E6 && r <= 0x1F1FF: // regional indicators (flags)
		return true
	}
	return false
}
