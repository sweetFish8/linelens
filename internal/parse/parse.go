// Package parse turns a LINE chat export (.txt) into structured messages.
//
// LINE exports are deceptively messy: tab-separated "HH:MM⇥sender⇥body" lines,
// date section headers, multi-line message bodies that continue on the next
// line with no prefix, and non-textual events ([スタンプ], [写真], calls,
// unsends, group system notices). iOS and Android differ slightly in the date
// header. This parser normalises all of that into a flat Message stream.
package parse

import (
	"bufio"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kind classifies what a message actually is, beyond its raw text.
type Kind string

const (
	KindText         Kind = "text"
	KindSticker      Kind = "sticker"
	KindPhoto        Kind = "photo"
	KindVideo        Kind = "video"
	KindFile         Kind = "file"
	KindAlbum        Kind = "album"
	KindVoice        Kind = "voice"
	KindCall         Kind = "call"          // completed call, has Duration
	KindMissedCall   Kind = "missed_call"   // ☎ 不在着信
	KindCanceledCall Kind = "canceled_call" // ☎ 通話をキャンセルしました
	KindUnsent       Kind = "unsent"        // メッセージの送信を取り消しました
	KindSystem       Kind = "system"        // join/leave/invite notices (no sender)
)

// Message is one normalised entry from the export.
type Message struct {
	Time     time.Time
	Sender   string // "" for system notices
	Body     string // full body, multi-line joined with "\n"
	Kind     Kind
	HasURL   bool
	Duration int // seconds, for completed calls
}

// Result is the outcome of parsing a whole export.
type Result struct {
	Conversation string // chat name from the header line
	Messages     []Message
}

var (
	// Header: "[LINE] 花子とのトーク履歴" or "[LINE] グループ名のトーク履歴"
	reHeader = regexp.MustCompile(`^\[LINE\]\s*(.+?)(?:との)?トーク履歴\s*$`)

	// Date section header. Covers iOS "2025/12/24(水)" and Android variants
	// "2025/12/24(水)" / "2025.12.24 水曜日" / "2025/12/24".
	reDate = regexp.MustCompile(`^(\d{4})[/.](\d{1,2})[/.](\d{1,2})(?:[(\s].*)?$`)

	// A message line begins with a time and a tab: "21:05\t..." .
	reTimePrefix = regexp.MustCompile(`^(\d{1,2}):(\d{2})\t`)

	reURL      = regexp.MustCompile(`https?://`)
	reCallDur  = regexp.MustCompile(`通話時間\s*(?:(\d+):)?(\d+):(\d+)`)
)

// Parse reads an export and returns the structured result. loc is the timezone
// the export was written in (LINE writes local wall-clock times); pass
// time.Local if unsure.
func Parse(r io.Reader, loc *time.Location) (*Result, error) {
	if loc == nil {
		loc = time.Local
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024) // tolerate long lines

	res := &Result{}
	var curDate time.Time
	haveDate := false

	flush := func(m *Message) {
		if m == nil {
			return
		}
		finalize(m)
		res.Messages = append(res.Messages, *m)
	}
	var pending *Message

	first := true
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n")
		if first {
			first = false
			line = strings.TrimPrefix(line, "\ufeff") // strip UTF-8 BOM
			if mm := reHeader.FindStringSubmatch(line); mm != nil {
				res.Conversation = strings.TrimSpace(mm[1])
				continue
			}
		}
		if strings.HasPrefix(line, "保存日時") {
			continue
		}

		if d := reDate.FindStringSubmatch(line); d != nil {
			y, _ := strconv.Atoi(d[1])
			mo, _ := strconv.Atoi(d[2])
			da, _ := strconv.Atoi(d[3])
			curDate = time.Date(y, time.Month(mo), da, 0, 0, 0, 0, loc)
			haveDate = true
			continue
		}

		if t := reTimePrefix.FindStringSubmatch(line); t != nil && haveDate {
			flush(pending)
			pending = newMessage(line, t, curDate, loc)
			continue
		}

		// Continuation of the previous message's body.
		if pending != nil {
			pending.Body += "\n" + line
		}
	}
	flush(pending)
	return res, sc.Err()
}

func newMessage(line string, t []string, date time.Time, loc *time.Location) *Message {
	h, _ := strconv.Atoi(t[1])
	mi, _ := strconv.Atoi(t[2])
	ts := time.Date(date.Year(), date.Month(), date.Day(), h, mi, 0, 0, loc)

	rest := line[len(t[0]):] // everything after "HH:MM\t"
	m := &Message{Time: ts}
	if i := strings.IndexByte(rest, '\t'); i >= 0 {
		m.Sender = rest[:i]
		m.Body = rest[i+1:]
	} else {
		// No second tab → a senderless system notice.
		m.Body = rest
		m.Kind = KindSystem
	}
	return m
}

// finalize classifies the message kind and derived fields from its body.
func finalize(m *Message) {
	b := strings.TrimSpace(m.Body)
	m.HasURL = reURL.MatchString(b)
	if m.Kind == KindSystem {
		return
	}
	switch {
	case b == "[スタンプ]":
		m.Kind = KindSticker
	case b == "[写真]" || b == "[画像]":
		m.Kind = KindPhoto
	case b == "[動画]":
		m.Kind = KindVideo
	case b == "[ファイル]":
		m.Kind = KindFile
	case b == "[アルバム]":
		m.Kind = KindAlbum
	case b == "[ボイスメッセージ]" || b == "[ボイスメモ]":
		m.Kind = KindVoice
	case strings.Contains(b, "通話時間"):
		m.Kind = KindCall
		m.Duration = parseCallDuration(b)
	case strings.Contains(b, "不在着信"):
		m.Kind = KindMissedCall
	case strings.Contains(b, "通話をキャンセル"):
		m.Kind = KindCanceledCall
	case strings.Contains(b, "メッセージの送信を取り消しました"):
		m.Kind = KindUnsent
	default:
		m.Kind = KindText
	}
}

func parseCallDuration(s string) int {
	mm := reCallDur.FindStringSubmatch(s)
	if mm == nil {
		return 0
	}
	hh, _ := strconv.Atoi(mm[1])
	mi, _ := strconv.Atoi(mm[2])
	se, _ := strconv.Atoi(mm[3])
	return hh*3600 + mi*60 + se
}
