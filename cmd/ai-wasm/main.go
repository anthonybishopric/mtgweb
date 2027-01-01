//go:build js && wasm

// Command ai-wasm is the computer opponent, compiled for a Web Worker. It
// exports aiDecide(viewJSON, budgetMs), which returns an answer as JSON, and
// aiDraft, which advises on drafting.
package main

import (
	"encoding/json"
	"syscall/js"
	"time"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/engine"
	"github.com/anthonybishopric/mtgweb/find"
	"github.com/anthonybishopric/mtgweb/limited"
)

func main() {
	db := engine.NewDB()
	players := map[int]*ai.Player{}
	js.Global().Set("aiDecide", js.FuncOf(func(_ js.Value, args []js.Value) (out any) {
		defer func() {
			if r := recover(); r != nil {
				out = map[string]any{"error": "the AI failed"}
			}
		}()
		var v engine.View
		if err := json.Unmarshal([]byte(args[0].String()), &v); err != nil {
			return map[string]any{"error": err.Error()}
		}
		// Types must all be registered before any filter that names them is compiled.
		defs := map[string]*engine.CardDef{}
		for k, src := range v.Defs {
			if d, err := engine.ParseCard(src); err == nil {
				engine.RegisterSubtypes(d.Types)
				defs[k] = d
			}
		}
		if len(defs) > 0 {
			engine.ForgetFilters()
		}
		for k, d := range defs {
			db.Add(k, d)
		}
		p := players[v.You]
		if p == nil {
			p = &ai.Player{Seat: v.You}
			players[v.You] = p
		}
		p.Budget = time.Duration(args[1].Float()) * time.Millisecond
		g, ok := v.Open(db)
		a, err := json.Marshal(p.Decide(g, ok))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return string(a)
	}))
	// aiDraft(op, json) gives the drafting AI's opinion: "rank" sorts the cards of
	// a pack for a pool, "build" makes a deck of a pool, and with "commander" after
	// them they do so for decks that have one.
	js.Global().Set("aiDraft", js.FuncOf(func(_ js.Value, args []js.Value) (out any) {
		defer func() {
			if r := recover(); r != nil {
				out = map[string]any{"error": "the AI failed"}
			}
		}()
		var in struct{ Pack, Pool []*limited.Card }
		if err := json.Unmarshal([]byte(args[1].String()), &in); err != nil {
			return map[string]any{"error": err.Error()}
		}
		var a any
		switch args[0].String() {
		case "rank":
			a = limited.Rank(in.Pack, in.Pool)
		case "build":
			a = limited.CommanderDeck{Deck: limited.Build(in.Pool)}
		case "rank commander":
			a = limited.RankCommander(in.Pack, in.Pool)
		case "build commander":
			a = limited.BuildCommander(in.Pool)
		}
		b, _ := json.Marshal(a)
		return string(b)
	}))
	// aiFind("learn", json) reads cards, and aiFind("find", json) looks for some among them.
	var pool find.Pool
	js.Global().Set("aiFind", js.FuncOf(func(_ js.Value, args []js.Value) (out any) {
		defer func() {
			if r := recover(); r != nil {
				out = map[string]any{"error": "the search failed"}
			}
		}()
		var in struct {
			Cards map[string]find.Source
			Sets  map[string]string
			Q     string
			Names []string
		}
		err := json.Unmarshal([]byte(args[1].String()), &in)
		var a []string
		if err == nil && args[0].String() == "learn" {
			err = pool.Learn(in.Cards, in.Sets)
		} else if err == nil {
			a, err = pool.Find(in.Q, in.Names)
		}
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		b, _ := json.Marshal(a)
		return string(b)
	}))
	js.Global().Call("aiReady")
	select {}
}
