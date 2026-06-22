// Command line-bunseki runs the local LINE chat analyzer (LINEトーク分析): a single binary that
// serves a dashboard, imports a LINE .txt export, and answers analytics and
// full-text search over it. All data stays on the machine.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"line-bunseki/internal/api"
	"line-bunseki/internal/parse"
	"line-bunseki/internal/store"
	"line-bunseki/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "listen address (loopback by default — your chats never leave the machine)")
	dbPath := flag.String("db", "line-bunseki.db", "SQLite database path")
	tz := flag.String("tz", "Local", "timezone the export was written in (e.g. Asia/Tokyo)")
	importPath := flag.String("import", "", "import a LINE .txt export at startup, then keep serving")
	flag.Parse()

	loc := time.Local
	if *tz != "" && *tz != "Local" {
		l, err := time.LoadLocation(*tz)
		if err != nil {
			log.Fatalf("invalid -tz %q: %v", *tz, err)
		}
		loc = l
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer st.Close()

	if *importPath != "" {
		if err := importFile(st, *importPath, loc); err != nil {
			log.Fatalf("import %s: %v", *importPath, err)
		}
	}

	srv := api.New(st, loc)
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(web.Assets()),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("LINEトーク分析 → http://%s  (db=%s, tz=%s)", *addr, *dbPath, loc)
		if n, _ := st.Count(); n > 0 {
			log.Printf("loaded %d messages", n)
		} else {
			log.Printf("no data yet — open the dashboard and drop your LINE .txt export")
		}
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("serve: %v", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	<-ctx.Done()
	log.Println("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
}

func importFile(st *store.Store, path string, loc *time.Location) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	res, err := parse.Parse(f, loc)
	if err != nil {
		return err
	}
	if res.Conversation == "" {
		res.Conversation = api.ConversationFromFilename(path)
	}
	if err := st.Import(context.Background(), res); err != nil {
		return err
	}
	log.Printf("imported %d messages from %q", len(res.Messages), res.Conversation)
	return nil
}
