// Command server runs the game.
//
// What differs from one place to another can be set in the environment, which is
// how it is hosted: PORT, DATABASE_URL, PUBLIC_URL (or RENDER_EXTERNAL_URL),
// GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET and ADMIN_EMAIL.
package main

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/anthonybishopric/mtgweb/server"
	"github.com/anthonybishopric/mtgweb/store"
	"github.com/anthonybishopric/mtgweb/web"
)

// env is the first of some variables that is set, or a fallback.
func env(fallback string, names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return fallback
}

func main() {
	at := "localhost:8080"
	if p := os.Getenv("PORT"); p != "" {
		at = ":" + p
	}
	addr := flag.String("addr", at, "address to listen on")
	db := flag.String("db", env("mtgweb.db", "DATABASE_URL"), "database: a postgres:// URL or a SQLite file")
	url := flag.String("url", env("", "PUBLIC_URL", "RENDER_EXTERNAL_URL"), "address that browsers use, such as https://example.com")
	dir := flag.String("web", "", "serve the page from this folder instead of the built-in copy")
	flag.Parse()

	st, err := store.Open(*db)
	if err != nil {
		log.Fatalf("opening the database: %v", err)
	}
	defer st.Close()
	var pages fs.FS = web.Files
	if *dir != "" {
		pages = os.DirFS(*dir)
	}
	s, err := server.New(server.Options{Store: st, Pages: pages, URL: *url, Admin: os.Getenv("ADMIN_EMAIL"),
		Google: server.Google{ID: os.Getenv("GOOGLE_CLIENT_ID"), Secret: os.Getenv("GOOGLE_CLIENT_SECRET")}})
	if err != nil {
		log.Fatal(err)
	}
	h := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// At the start as well as daily, because a server that sleeps when nobody plays
	// may never run for a day.
	const day = 24 * time.Hour
	tidy := func() {
		if err := errors.Join(st.Forget(), st.Prune(30*day, 90*day)); err != nil {
			log.Printf("error: tidying the database: %v", err)
		}
	}
	go tidy()
	done := make(chan struct{})
	go func() {
		defer close(done)
		minute, daily := time.NewTicker(time.Minute), time.NewTicker(day)
		for {
			select {
			case <-minute.C:
				s.Sweep(10 * time.Minute)
			case <-daily.C:
				tidy()
			case <-ctx.Done():
				c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				h.Shutdown(c) // takes no new connections and waits for requests
				s.Close()     // then lets go of the games being played
				return
			}
		}
	}()
	log.Printf("listening on %s", *addr)
	if err := h.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
}
