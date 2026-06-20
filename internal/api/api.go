// Package api serves the JSON endpoints and the embedded dashboard. Everything
// runs locally; no request ever leaves the machine.
package api

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"linelens/internal/parse"
	"linelens/internal/stats"
	"linelens/internal/store"
)

// maxUpload caps the import body. Even very chatty multi-year exports are well
// under this; it's a guard against accidental huge uploads.
const maxUpload = 200 << 20 // 200 MiB

type Server struct {
	store *store.Store
	loc   *time.Location
	now   func() time.Time
}

func New(s *store.Store, loc *time.Location) *Server {
	if loc == nil {
		loc = time.Local
	}
	return &Server{store: s, loc: loc, now: time.Now}
}

// Handler wires routes. Static assets come from the embedded filesystem.
func (s *Server) Handler(assets fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/import", s.handleImport)
	mux.HandleFunc("GET /api/summary", s.handleSummary)
	mux.HandleFunc("GET /api/activity", s.handleActivity)
	mux.HandleFunc("GET /api/dynamics", s.handleDynamics)
	mux.HandleFunc("GET /api/highlights", s.handleHighlights)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.Handle("GET /", http.FileServerFS(assets))
	return mux
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "ファイルの読み込みに失敗しました: "+err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file フィールドが必要です")
		return
	}
	defer file.Close()

	res, err := parse.Parse(file, s.loc)
	if err != nil && err != io.EOF {
		writeErr(w, http.StatusBadRequest, "解析エラー: "+err.Error())
		return
	}
	if len(res.Messages) == 0 {
		writeErr(w, http.StatusBadRequest, "メッセージが見つかりませんでした。LINEの「トーク履歴を送信」で出力した .txt か確認してください")
		return
	}
	if err := s.store.Import(r.Context(), res); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存エラー: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{
		"conversation": res.Conversation,
		"imported":     len(res.Messages),
	})
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	conv, _ := s.store.Conversation()
	out, err := stats.BuildSummary(r.Context(), s.store.DB(), s.loc, conv)
	respond(w, out, err)
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	out, err := stats.BuildActivity(r.Context(), s.store.DB(), s.loc)
	respond(w, out, err)
}

func (s *Server) handleDynamics(w http.ResponseWriter, r *http.Request) {
	out, err := stats.BuildDynamics(r.Context(), s.store.DB(), s.loc)
	respond(w, out, err)
}

func (s *Server) handleHighlights(w http.ResponseWriter, r *http.Request) {
	out, err := stats.BuildHighlights(r.Context(), s.store.DB(), s.loc, s.now().In(s.loc))
	respond(w, out, err)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	hits, err := s.store.Search(r.Context(), q, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if hits == nil {
		hits = []store.SearchHit{}
	}
	writeJSON(w, map[string]any{"query": q, "hits": hits})
}

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, v)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
