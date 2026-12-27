// Command server runs the game.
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

func main() {
	addr := flag.String("addr", "localhost:8080", "address to listen on")
	db := flag.String("db", "mtgweb.db", "database file")
	dir := flag.String("web", "", "serve the page from this folder instead of the built-in copy")
	secure := flag.Bool("secure", false, "mark cookies as HTTPS-only (set this behind a TLS proxy)")
	flag.Parse()

	st, err := store.Open(*db)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	var pages fs.FS = web.Files
	if *dir != "" {
		pages = os.DirFS(*dir)
	}
	s, err := server.New(server.Options{Store: st, Pages: pages, Secure: *secure})
	if err != nil {
		log.Fatal(err)
	}
	h := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		for {
			select {
			case <-time.After(time.Minute):
				s.Sweep(10 * time.Minute)
			case <-ctx.Done():
				c, done := context.WithTimeout(context.Background(), 5*time.Second)
				defer done()
				h.Shutdown(c)
				return
			}
		}
	}()
	log.Printf("listening on http://%s", *addr)
	if err := h.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
