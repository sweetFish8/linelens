// Package store persists parsed messages in SQLite and provides full-text
// search. Japanese has no word boundaries, so we use FTS5's trigram tokenizer
// (substring matching on 3-grams) instead of the default unicode word splitter,
// which would never match inside Japanese runs.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"line-bunseki/internal/parse"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS messages (
    id       INTEGER PRIMARY KEY,
    ts       INTEGER NOT NULL,
    sender   TEXT NOT NULL,
    body     TEXT NOT NULL,
    kind     TEXT NOT NULL,
    has_url  INTEGER NOT NULL DEFAULT 0,
    duration INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS messages_ts_idx ON messages(ts);
CREATE INDEX IF NOT EXISTS messages_sender_idx ON messages(sender);

CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts
USING fts5(body, content='messages', content_rowid='id', tokenize='trigram');
`

// Store wraps the SQLite connection.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) a database at path. Use ":memory:" for tests.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// WAL + a single writer keeps the embedded DB honest under concurrent reads.
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("pragma %q: %w", pragma, err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db: db}, nil
}

// DB exposes the underlying handle for read-only analytics queries.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Close() error { return s.db.Close() }

// Conversation returns the stored chat name (empty if none imported yet).
func (s *Store) Conversation() (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key='conversation'`).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// Count returns how many messages are loaded.
func (s *Store) Count() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&n)
	return n, err
}

// Import replaces all stored data with the given parse result.
func (s *Store) Import(ctx context.Context, res *parse.Result) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 'rebuild' (below) fully reconstructs the FTS index from the messages
	// table, so clearing the base tables here is enough.
	for _, stmt := range []string{
		`DELETE FROM messages`,
		`DELETE FROM meta`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("reset (%s): %w", stmt, err)
		}
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO meta(key,value) VALUES('conversation',?)`, res.Conversation); err != nil {
		return err
	}

	ins, err := tx.PrepareContext(ctx,
		`INSERT INTO messages(ts,sender,body,kind,has_url,duration) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer ins.Close()

	for _, m := range res.Messages {
		hasURL := 0
		if m.HasURL {
			hasURL = 1
		}
		if _, err := ins.ExecContext(ctx,
			m.Time.Unix(), m.Sender, m.Body, string(m.Kind), hasURL, m.Duration); err != nil {
			return err
		}
	}

	// External-content FTS index is built from the base table in one shot.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO messages_fts(messages_fts) VALUES('rebuild')`); err != nil {
		return fmt.Errorf("fts rebuild: %w", err)
	}
	return tx.Commit()
}

// SearchHit is one full-text search result.
type SearchHit struct {
	ID      int64  `json:"id"`
	TS      int64  `json:"ts"`
	Sender  string `json:"sender"`
	Snippet string `json:"snippet"`
	Kind    string `json:"kind"`
}

// Search runs a full-text query. Trigram FTS needs >=3 characters; shorter
// queries fall back to a LIKE scan so single-kanji lookups still work.
func (s *Store) Search(ctx context.Context, q string, limit int) ([]SearchHit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	if len([]rune(q)) < 3 {
		rows, err := s.db.QueryContext(ctx,
			`SELECT id, ts, sender, body, kind FROM messages
			 WHERE body LIKE '%' || ? || '%' ORDER BY ts DESC LIMIT ?`, q, limit)
		if err != nil {
			return nil, err
		}
		return scanLike(rows)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT m.id, m.ts, m.sender,
		        snippet(messages_fts, 0, '«', '»', '…', 12) AS snip, m.kind
		 FROM messages_fts
		 JOIN messages m ON m.id = messages_fts.rowid
		 WHERE messages_fts MATCH ?
		 ORDER BY m.ts DESC LIMIT ?`, ftsQuote(q), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []SearchHit
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ID, &h.TS, &h.Sender, &h.Snippet, &h.Kind); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

func scanLike(rows *sql.Rows) ([]SearchHit, error) {
	defer rows.Close()
	var hits []SearchHit
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ID, &h.TS, &h.Sender, &h.Snippet, &h.Kind); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// ftsQuote wraps the query as a single quoted FTS5 string so punctuation and
// spaces in the user's input can't break the MATCH grammar.
func ftsQuote(q string) string {
	return `"` + strings.ReplaceAll(q, `"`, `""`) + `"`
}
