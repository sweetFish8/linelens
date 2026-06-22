// Package stats computes the analytics that make the export interesting:
// who talks more, when, how fast people reply, who starts conversations, and
// the little highlights (top emoji, catchphrases, "on this day").
//
// Time-bucketed metrics are computed in Go after loading rows once, so they
// honour the chat's wall-clock timezone (including DST) rather than a fixed
// SQL offset. Sender/kind totals that don't depend on local time use SQL.
package stats

import (
	"context"
	"database/sql"
	"sort"
	"time"
)

// record is a lightweight in-memory row used by the sequential metrics.
type record struct {
	ts     time.Time
	sender string
	kind   string
	body   string
}

// load pulls every message once, converted into the chat's local timezone.
func load(ctx context.Context, db *sql.DB, loc *time.Location) ([]record, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT ts, sender, kind, body FROM messages ORDER BY ts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var recs []record
	for rows.Next() {
		var ts int64
		var r record
		if err := rows.Scan(&ts, &r.sender, &r.kind, &r.body); err != nil {
			return nil, err
		}
		r.ts = time.Unix(ts, 0).In(loc)
		recs = append(recs, r)
	}
	return recs, rows.Err()
}

// ---- Summary ---------------------------------------------------------------

type SenderStat struct {
	Sender   string  `json:"sender"`
	Messages int     `json:"messages"`
	Share    float64 `json:"share"` // 0..1
	Chars    int     `json:"chars"`
	Stickers int     `json:"stickers"`
	Photos   int     `json:"photos"`
	Videos   int     `json:"videos"`
	Files    int     `json:"files"`
	Voices   int     `json:"voices"`
	Albums   int     `json:"albums"`
	Calls    int     `json:"calls"`
	CallSecs int     `json:"call_secs"`
	// MediaShare is the fraction of this sender's messages that are non-text
	// (sticker/photo/video/file/voice/album). 0..1.
	MediaShare float64 `json:"media_share"`
}

type Summary struct {
	Conversation string        `json:"conversation"`
	Total        int           `json:"total"`
	FirstTS      int64         `json:"first_ts"`
	LastTS       int64         `json:"last_ts"`
	ActiveDays   int           `json:"active_days"`
	SpanDays     int           `json:"span_days"`
	Senders      []SenderStat  `json:"senders"`
}

func BuildSummary(ctx context.Context, db *sql.DB, loc *time.Location, conversation string) (*Summary, error) {
	recs, err := load(ctx, db, loc)
	if err != nil {
		return nil, err
	}
	s := &Summary{Conversation: conversation, Total: len(recs)}
	if len(recs) == 0 {
		return s, nil
	}
	s.FirstTS = recs[0].ts.Unix()
	s.LastTS = recs[len(recs)-1].ts.Unix()
	s.SpanDays = int(recs[len(recs)-1].ts.Sub(recs[0].ts).Hours()/24) + 1

	bySender := map[string]*SenderStat{}
	days := map[string]bool{}
	order := []string{}
	for _, r := range recs {
		days[r.ts.Format("2006-01-02")] = true
		if r.sender == "" {
			continue // system notice
		}
		st := bySender[r.sender]
		if st == nil {
			st = &SenderStat{Sender: r.sender}
			bySender[r.sender] = st
			order = append(order, r.sender)
		}
		st.Messages++
		st.Chars += len([]rune(r.body))
		switch r.kind {
		case "sticker":
			st.Stickers++
		case "photo":
			st.Photos++
		case "video":
			st.Videos++
		case "file":
			st.Files++
		case "voice":
			st.Voices++
		case "album":
			st.Albums++
		case "call":
			st.Calls++
		}
	}
	// call seconds need the duration column
	durRows, err := db.QueryContext(ctx,
		`SELECT sender, COALESCE(SUM(duration),0) FROM messages WHERE kind='call' GROUP BY sender`)
	if err == nil {
		for durRows.Next() {
			var sndr string
			var secs int
			if durRows.Scan(&sndr, &secs) == nil {
				if st := bySender[sndr]; st != nil {
					st.CallSecs = secs
				}
			}
		}
		durRows.Close()
	}

	s.ActiveDays = len(days)
	for _, name := range order {
		st := bySender[name]
		st.Share = float64(st.Messages) / float64(s.Total)
		if st.Messages > 0 {
			media := st.Stickers + st.Photos + st.Videos + st.Files + st.Voices + st.Albums
			st.MediaShare = float64(media) / float64(st.Messages)
		}
		s.Senders = append(s.Senders, *st)
	}
	sort.Slice(s.Senders, func(i, j int) bool { return s.Senders[i].Messages > s.Senders[j].Messages })
	return s, nil
}

// ---- Activity: heatmap + monthly timeline ----------------------------------

type Activity struct {
	Heatmap  [7][24]int    `json:"heatmap"` // [weekday Sun=0][hour]
	Timeline []MonthBucket `json:"timeline"`
	PeakHour int           `json:"peak_hour"`
	PeakDay  int           `json:"peak_day"`
}

type MonthBucket struct {
	Month string `json:"month"` // "2025-12"
	Count int    `json:"count"`
}

func BuildActivity(ctx context.Context, db *sql.DB, loc *time.Location) (*Activity, error) {
	recs, err := load(ctx, db, loc)
	if err != nil {
		return nil, err
	}
	a := &Activity{}
	months := map[string]int{}
	var order []string
	best := -1
	for _, r := range recs {
		a.Heatmap[int(r.ts.Weekday())][r.ts.Hour()]++
		m := r.ts.Format("2006-01")
		if _, ok := months[m]; !ok {
			order = append(order, m)
		}
		months[m]++
	}
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			if a.Heatmap[d][h] > best {
				best = a.Heatmap[d][h]
				a.PeakDay, a.PeakHour = d, h
			}
		}
	}
	sort.Strings(order)
	for _, m := range order {
		a.Timeline = append(a.Timeline, MonthBucket{Month: m, Count: months[m]})
	}
	return a, nil
}

// ---- Dynamics: reply latency, who starts/ends, streaks ---------------------

type Dynamics struct {
	ReplyMedianSecs map[string]int `json:"reply_median_secs"`
	Starts          map[string]int `json:"starts"`
	Ends            map[string]int `json:"ends"`
	LongestStreak   int            `json:"longest_streak_days"`
	SessionGapHours int            `json:"session_gap_hours"`
}

// sessionGap is how long a silence must be to count as a new conversation.
const sessionGap = 6 * time.Hour

func BuildDynamics(ctx context.Context, db *sql.DB, loc *time.Location) (*Dynamics, error) {
	recs, err := load(ctx, db, loc)
	if err != nil {
		return nil, err
	}
	d := &Dynamics{
		ReplyMedianSecs: map[string]int{},
		Starts:          map[string]int{},
		Ends:            map[string]int{},
		SessionGapHours: int(sessionGap.Hours()),
	}
	// reply latencies: when the sender changes within a session, the gap is a
	// reply time attributed to the responder.
	latencies := map[string][]float64{}
	for i := 1; i < len(recs); i++ {
		prev, cur := recs[i-1], recs[i]
		if cur.sender == "" || prev.sender == "" {
			continue
		}
		gap := cur.ts.Sub(prev.ts)
		if cur.sender != prev.sender && gap < sessionGap {
			latencies[cur.sender] = append(latencies[cur.sender], gap.Seconds())
		}
	}
	for sndr, xs := range latencies {
		d.ReplyMedianSecs[sndr] = int(median(xs))
	}

	// sessions: first message after a long gap is a "start"; the last before a
	// gap (or the very end) is an "end".
	for i, r := range recs {
		if r.sender == "" {
			continue
		}
		newSession := i == 0 || recs[i-1].sender == "" || r.ts.Sub(recs[i-1].ts) >= sessionGap
		if newSession {
			d.Starts[r.sender]++
		}
		endSession := i == len(recs)-1 || recs[i+1].sender == "" || recs[i+1].ts.Sub(r.ts) >= sessionGap
		if endSession {
			d.Ends[r.sender]++
		}
	}

	d.LongestStreak = longestStreak(recs, loc)
	return d, nil
}

func longestStreak(recs []record, loc *time.Location) int {
	dayset := map[string]bool{}
	for _, r := range recs {
		dayset[r.ts.Format("2006-01-02")] = true
	}
	if len(dayset) == 0 {
		return 0
	}
	days := make([]time.Time, 0, len(dayset))
	for d := range dayset {
		t, _ := time.ParseInLocation("2006-01-02", d, loc)
		days = append(days, t)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Before(days[j]) })
	best, run := 1, 1
	for i := 1; i < len(days); i++ {
		if days[i].Sub(days[i-1]) == 24*time.Hour {
			run++
		} else {
			run = 1
		}
		if run > best {
			best = run
		}
	}
	return best
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sort.Float64s(xs)
	n := len(xs)
	if n%2 == 1 {
		return xs[n/2]
	}
	return (xs[n/2-1] + xs[n/2]) / 2
}
