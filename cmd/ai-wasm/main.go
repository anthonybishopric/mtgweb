//go:build js && wasm

// Command ai-wasm is the computer opponent, compiled for a Web Worker. It
// exports one function: aiDecide(viewJSON, budgetMs) returns the answer as JSON.
package main

import (
	"encoding/json"
	"syscall/js"
	"time"

	"github.com/anthonybishopric/mtgweb/ai"
	"github.com/anthonybishopric/mtgweb/engine"
)

func main() {
	db := engine.NewDB()
	players := map[int]*ai.Player{}
	js.Global().Set("aiDecide", js.FuncOf(func(_ js.Value, args []js.Value) (out any) {
		defer func() {
			if r := recover(); r != nil {
				out = js.ValueOf(map[string]any{"error": js.ValueOf("the AI failed").String()})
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
	js.Global().Call("aiReady")
	select {}
}
