// Command soak plays games against a server that is running somewhere, the way
// browsers do, and tells of every answer that takes long and every connection
// that breaks. It plays as guests, who leave when it is done.
//
//	go run ./cmd/soak -url https://mtgweb.example.com -think 3s,20s -for 20m
//
// It can also fill the seats of a lobby, to play with people or to try the page:
//
//	go run ./cmd/soak -join ABC234 -deck "precon:Draconic Destruction" -think 1s,1s
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/data"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/limited"
)

var (
	server = flag.String("url", "http://localhost:8080", "the server")
	think  = flag.String("think", "2s", "how long the person takes for a decision; a list plays that many games at once")
	during = flag.Duration("for", 5*time.Minute, "how long to play")
	slow   = flag.Duration("slow", time.Second, "tell of answers that take longer")
	hung   = flag.Duration("hung", 60*time.Second, "give up on an answer after this long")
	set    = flag.String("set", "", "code of the set to play sealed with; any if empty")
	join   = flag.String("join", "", "code of a lobby to play in instead")
	deck   = flag.String("deck", "Red", "what to play with there, as the page names it")
)

type person struct {
	name  string
	think time.Duration
	http  *http.Client

	took   []time.Duration
	breaks int
	hangs  int
	games  int
}

func (p *person) say(f string, a ...any) { log.Printf("%-8s "+f, append([]any{p.name}, a...)...) }

func (p *person) post(path string, in, out any) error {
	b, _ := json.Marshal(in)
	method := "POST"
	if in == nil {
		method = "GET"
	}
	r, _ := http.NewRequest(method, *server+path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	start := time.Now()
	res, err := p.http.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if d := time.Since(start); d > *slow {
		p.say("%s took %v", path, d.Round(time.Millisecond))
	}
	if err != nil {
		return err
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("%s: %d %.200s", path, res.StatusCode, raw)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// meet sits in a lobby and is ready whenever that is asked for.
func (p *person) meet(ctx context.Context, last string) (string, error) {
	for ctx.Err() == nil {
		var v struct {
			T, Game, Kind, Pod string
			Long               bool
			You                int
			Seats              []*struct{ Ready bool }
		}
		if err := p.post("/api/lobby/"+*join+"/enter", map[string]any{}, &v); err != nil {
			return "", err
		}
		if v.T == "draft" && v.Pod != last {
			return v.Pod, p.draft(ctx, v.Pod)
		}
		if v.T != "lobby" {
			return "", fmt.Errorf("the lobby is %s", v.T)
		}
		if v.Kind == "draft" && v.Pod != "" && v.Pod != last {
			return v.Pod, p.draft(ctx, v.Pod)
		}
		if v.Game != "" && v.Game != last {
			return v.Game, nil
		}
		// If all are ready but nothing happens, somebody who was not has left; saying it again starts the game.
		sat, waits := 0, 0
		for _, x := range v.Seats {
			if x != nil {
				sat++
				if !x.Ready {
					waits++
				}
			}
		}
		if v.Game == "" && (!v.Seats[v.You].Ready || sat > 1 && waits == 0 && !(v.Long && v.Kind == "draft")) {
			p.post("/api/lobby/"+*join, map[string]any{"ready": map[string]string{"deck": map[bool]string{true: "draft", false: *deck}[v.Kind == "draft"]}}, nil)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return "", ctx.Err()
}

// errDrafted says that what was joined was a draft, which is over now.
var errDrafted = errors.New("the draft is over")

// draft drafts at a pod, always the first cards, and plays its tournament.
func (p *person) draft(ctx context.Context, id string) error {
	p.say("drafts %s", id)
	at, started := "/api/pod/"+id, ""
	for ctx.Err() == nil {
		var v struct {
			Stage, Event string
			You          int
			Took         []int
			Seats        []struct{ Busy bool }
			Draft        struct {
				Pack, Pool []limited.Picked
				Format     limited.Format
			}
			Rounds [][]struct {
				Seats [2]int
				Ready [2]bool
				Over  bool
				Game  string
			}
		}
		if err := p.post(at, map[string]any{}, &v); err != nil {
			return err
		}
		switch {
		case v.Stage == "over":
			return errDrafted
		case v.Stage == "draft" && v.Took == nil:
			var take []int
			for i := range min(v.Draft.Format.Take, len(v.Draft.Pack)) {
				take = append(take, i)
			}
			p.post(at, map[string]any{"take": take, "have": len(v.Draft.Pool)}, nil)
		case v.Stage == "play" && v.Seats[v.You].Busy:
			var e struct {
				Deck  []string
				Leads [][]engine.Lead
			}
			if err := p.post("/api/event/"+v.Event, nil, &e); err != nil {
				return err
			}
			var leads []engine.Lead
			if len(e.Leads) > 0 {
				leads = e.Leads[0]
			}
			if err := p.post("/api/event/"+v.Event+"/deck", map[string]any{"deck": e.Deck, "leads": leads}, nil); err != nil {
				return err
			}
		case v.Stage == "play":
			for _, m := range v.Rounds[len(v.Rounds)-1] {
				me := slices.Index(m.Seats[:], v.You)
				if me < 0 || m.Over {
					continue
				}
				if m.Game != "" && m.Game != started {
					started = m.Game
					p.games++
					if err := p.play(ctx, m.Game); err != nil {
						return err
					}
				} else if m.Game == "" && !m.Ready[me] {
					p.post(at, map[string]any{"ready": true}, nil)
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return ctx.Err()
}

// next finds a game to play: that of an event against the computer.
func (p *person) next(event *string) (string, error) {
	if *event == "" {
		var sets []struct{ Code string }
		if err := p.post("/api/sets", nil, &sets); err != nil {
			return "", err
		}
		code := *set
		if code == "" {
			code = sets[rand.IntN(len(sets))].Code
		}
		var e struct {
			ID    string
			Pool  []limited.Picked
			Cards map[string]*limited.Card
		}
		if err := p.post("/api/events", map[string]any{"kind": "sealed", "sets": slices.Repeat([]string{code}, 6)}, &e); err != nil {
			return "", err
		}
		var pool []*limited.Card
		for _, c := range e.Pool {
			pool = append(pool, e.Cards[c.Set+"|"+c.Name])
		}
		if err := p.post("/api/event/"+e.ID+"/deck", map[string]any{"deck": limited.Build(pool)}, nil); err != nil {
			return "", err
		}
		*event = e.ID
	}
	var r struct{ Out struct{ Game string } }
	err := p.post("/api/event/"+*event+"/rival", map[string]any{"seat": 1 + rand.IntN(7)}, &r)
	return r.Out.Game, err
}

type message struct {
	T     string
	Seat  int
	AI    bool
	View  *engine.View
	Error string
}

// play plays a game to its end over as many connections as that takes.
func (p *person) play(ctx context.Context, game string) error {
	db := data.Load().DB
	var ais []*ai.Player
	for i := range engine.MaxPlayers {
		ais = append(ais, &ai.Player{Seat: i, Budget: 60 * time.Millisecond})
	}
	first := true
	for ctx.Err() == nil {
		start := time.Now()
		dc, done := context.WithTimeout(ctx, *hung)
		ws, res, err := websocket.Dial(dc, "ws"+strings.TrimPrefix(*server, "http")+"/ws/game/"+game, &websocket.DialOptions{HTTPClient: p.http, CompressionMode: websocket.CompressionContextTakeover})
		done()
		if err != nil {
			code := 0
			if res != nil {
				code = res.StatusCode
			}
			p.say("CANNOT CONNECT after %v: status %d, %v", time.Since(start).Round(time.Millisecond), code, err)
			time.Sleep(time.Second)
			continue
		}
		if d := time.Since(start); d > *slow || !first {
			p.say("connected in %v", d.Round(time.Millisecond))
		}
		first = false
		ws.SetReadLimit(1 << 24)
		over, err := p.sit(ctx, ws, db, ais)
		ws.CloseNow()
		if over || ctx.Err() != nil {
			return nil
		}
		p.breaks++
		p.say("BROKEN after %v: %v (close status %v)", time.Since(start).Round(time.Second), err, websocket.CloseStatus(err))
	}
	return nil
}

func (p *person) sit(ctx context.Context, ws *websocket.Conn, db *engine.DB, ais []*ai.Player) (over bool, err error) {
	in, broken := make(chan message, 64), make(chan error, 1)
	go func() { // reads all the time, as a browser does, or pings would not be answered
		for {
			_, raw, err := ws.Read(ctx)
			if err != nil {
				broken <- err
				return
			}
			var m message
			if err := json.Unmarshal(raw, &m); err != nil {
				broken <- err
				return
			}
			in <- m
		}
	}()
	var sent time.Time // when the answer went out that is waited for
	what := ""
	late := time.NewTicker(time.Second)
	defer late.Stop()
	told := false
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case err := <-broken:
			if !sent.IsZero() {
				p.say("it broke %v after an answer (%s)", time.Since(sent).Round(time.Millisecond), what)
			}
			return false, err
		case <-late.C:
			if d := time.Since(sent); !sent.IsZero() && d > 5*time.Second && !told {
				told = true
				p.hangs++
				p.say("HANGS: no reply for %v (%s)", d.Round(time.Second), what)
			} else if !sent.IsZero() && d > *hung {
				return false, errors.New("gave up waiting")
			}
		case m := <-in:
			if m.T == "error" {
				p.say("error: %s", m.Error)
			}
			if m.T != "view" {
				continue
			}
			if !sent.IsZero() {
				d := time.Since(sent)
				p.took = append(p.took, d)
				if d > *slow {
					p.say("answer took %v (%s, %d permanents)", d.Round(time.Millisecond), what, len(m.View.State.Field))
				}
				sent, told = time.Time{}, false
			}
			if m.View.State.Over {
				return true, nil
			}
			d := m.View.Decision
			if d == nil {
				continue
			}
			g, ok := m.View.Open(db)
			a := ais[m.Seat].Decide(g, ok)
			if !m.AI && p.think > 0 {
				select {
				case <-time.After(time.Duration(float64(p.think) * (0.5 + rand.Float64()))):
				case <-ctx.Done():
				case err := <-broken:
					return false, fmt.Errorf("while thinking: %w", err)
				}
			}
			b, _ := json.Marshal(map[string]any{"t": "answer", "seat": m.Seat, "seq": d.Seq, "answer": a})
			sent, what = time.Now(), fmt.Sprintf("seat %d %s", m.Seat, d.Kind)
			wc, done := context.WithTimeout(ctx, *hung)
			err := ws.Write(wc, websocket.MessageText, b)
			done()
			if err != nil {
				return false, err
			}
		}
	}
}

func main() {
	flag.Parse()
	log.SetFlags(log.Ltime)
	data.Load()
	ctx, stop := context.WithTimeout(context.Background(), *during)
	defer stop()
	var all []*person
	var wg sync.WaitGroup
	for i, t := range strings.Split(*think, ",") {
		d, err := time.ParseDuration(t)
		if err != nil {
			log.Fatal(err)
		}
		jar, _ := cookiejar.New(nil)
		p := &person{name: fmt.Sprintf("Soak %d", i+1), think: d, http: &http.Client{Jar: jar}}
		all = append(all, p)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.post("/api/session", map[string]string{"name": p.name}, nil); err != nil {
				p.say("%v", err)
				return
			}
			defer p.post("/api/signout", map[string]any{}, nil)
			event, game := "", ""
			for ctx.Err() == nil {
				var err error
				if *join != "" {
					game, err = p.meet(ctx, game)
				} else {
					game, err = p.next(&event)
				}
				if err == nil {
					p.say("plays %s, thinking for %v", game, p.think)
					err = p.play(ctx, game)
					p.games++
				}
				if err != nil {
					p.say("%v", err)
					if errors.Is(err, errDrafted) {
						break
					}
					time.Sleep(3 * time.Second)
				}
			}
		}()
	}
	wg.Wait()
	bad := 0
	for _, p := range all {
		slices.Sort(p.took)
		at := func(q float64) time.Duration {
			if len(p.took) == 0 {
				return 0
			}
			return p.took[int(q*float64(len(p.took)-1))].Round(time.Millisecond)
		}
		p.say("%d games, %d answers: median %v, 95%% %v, 99%% %v, worst %v; %d hangs, %d broken connections", p.games, len(p.took), at(.5), at(.95), at(.99), at(1), p.hangs, p.breaks)
		bad += p.hangs + p.breaks
	}
	if bad > 0 {
		log.Fatal("FAILED")
	}
}
