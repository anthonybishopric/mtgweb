package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// stage puts the game that is open on the page into a position. It changes what the server
// has saved while it is down. Each player has only the named creatures and planeswalkers.
func stage(addr, where string, phase int, first string, fields map[string][]string, attack func(seat map[string]int, card map[string]int) (active int, attacks []any)) {
	srv.Process.Kill()
	srv.Wait()
	sql := func(q string) string {
		b, err := exec.Command("sqlite3", where, q).CombinedOutput()
		if err != nil {
			fail("%v: %s", err, b)
		}
		return strings.TrimSpace(string(b))
	}
	id := strings.TrimPrefix(js(`location.pathname`), "/game/")
	b, err := hex.DecodeString(sql(`SELECT hex(state) FROM games WHERE id = '` + id + `'`))
	if err != nil {
		fail("%v", err)
	}
	var saved map[string]any
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber() // the random numbers do not fit otherwise
	if err := d.Decode(&saved); err != nil {
		fail("%v", err)
	}
	s := saved["base"].(map[string]any)
	cards := s["cards"].([]any)
	num := func(x any) int { n, _ := x.(json.Number).Int64(); return int(n) }
	seat, card := map[string]int{}, map[string]int{}
	field := []any{}
	was, _ := s["field"].([]any)
	for _, id := range was { // what is there goes to the graveyard, as far as anybody can tell
		c := cards[num(id)].(map[string]any)
		c["zone"] = 0
	}
	for i, x := range s["players"].([]any) {
		p := x.(map[string]any)
		name := p["name"].(string)
		seat[name] = i
		who := name
		if name != "Tester" {
			who = "other"
			if name == first {
				who = "front"
			}
		}
		lib := p["lib"].([]any)
		for _, n := range fields[who] {
			id := num(lib[len(lib)-1])
			lib = lib[:len(lib)-1]
			c := map[string]any{"id": id, "def": n, "own": i, "ctl": i, "base": i, "zone": zoneField}
			if strings.HasPrefix(n, "Jace") {
				c["cnt"] = map[string]int{"LOYALTY": 3}
			}
			cards[id] = c
			card[who+" "+n] = id
			field = append(field, id)
		}
		p["lib"] = lib
	}
	s["field"], s["setup"], s["turn"], s["began"], s["stack"], s["passes"], s["phase"] = field, 0, 7, false, []any{}, 0, phase
	active, attacks := attack(seat, card)
	s["active"], s["prio"], s["attacks"] = active, active, attacks
	delete(s, "waiting")
	delete(saved, "ans")
	if b, err = json.Marshal(saved); err != nil {
		fail("%v", err)
	}
	sql(`UPDATE games SET rev = rev + 1, state = CAST(X'` + hex.EncodeToString(b) + `' AS TEXT) WHERE id = '` + id + `'`)
	serve(addr, where)
	js(`location.reload()`)
}

const zoneField = 3

// combat sends creatures at two players and a planeswalker, and then blocks, by groups.
func combat(addr, where string) {
	company(addr, 2)
	first := js(`document.querySelector('.chip[aria-pressed=true] > span:last-child').textContent`)
	other := js(`document.querySelector('.chip[aria-pressed=false] > span:last-child').textContent`)
	card := func(n string) string {
		return fmt.Sprintf(`document.querySelector('.row .card[aria-label="%s"]%%s')`, n)
	}
	mine := func(n string) string { return fmt.Sprintf(card(n), ".mine") }
	theirs := func(n string) string { return fmt.Sprintf(card(n), ":not(.mine)") }
	tap := func(e string) { wait(e); js(e + `.click()`) }
	says := func(t string) { wait(fmt.Sprintf(`document.querySelector('.prompt')?.textContent.includes(%q)`, t)) }
	goes := func(n, to string) {
		wait(fmt.Sprintf(`%s?.querySelector('.aim')?.textContent===%q`, mine(n), to))
	}

	stage(addr, where, 5, first, map[string][]string{"Tester": {"Hill Giant", "Grizzly Bears", "Serra Angel", "Juggernaut"}, "front": {"Jace Beleren", "Wind Drake"}, "other": {"Wind Drake"}},
		func(seat, _ map[string]int) (int, []any) { return seat["Tester"], []any{} })
	wait(mine("Juggernaut"))
	goes("Juggernaut", "→ "+first) // it must attack
	tap(mine("Hill Giant"))
	says("1 creature")
	tap(mine("Grizzly Bears"))
	says("2 creatures")
	says("to attack " + first)
	wait(theirs("Jace Beleren") + `.matches('.can.harm')`)
	shot("combat-group")
	tap(theirs("Jace Beleren"))
	goes("Hill Giant", "→ Jace Beleren")
	goes("Grizzly Bears", "→ Jace Beleren")
	tap(mine("Serra Angel"))
	js(`document.querySelector('.chip[aria-pressed=false]').click()`) // the name of the other one
	goes("Serra Angel", "→ "+other)
	wait(`document.querySelector('.chip[aria-pressed=true] > span:last-child').textContent===` + fmt.Sprintf("%q", other) + `&&!document.querySelector('.turning')`)
	goes("Juggernaut", "→ "+other) // it was sent at nobody, so it follows the view
	tap(mine("Grizzly Bears"))     // back into the group
	goes("Grizzly Bears", "→ "+other)
	tap(mine("Grizzly Bears")) // and out of the attack
	wait(`!` + mine("Grizzly Bears") + `.matches('.going')`)
	shot("combat-sent")
	click("Attack with 3")
	wait(`document.querySelectorAll('.mine.attacking').length===3`)
	if p := js(`document.querySelector('.prompt').textContent`); strings.Contains(p, " attacks") {
		fail("it still asks: %s", p)
	}
	at := js(`['Hill Giant','Serra Angel','Juggernaut'].map(n=>document.querySelector('.mine.attacking[aria-label="'+n+'"] .at').textContent).join()`)
	if at != "→ Jace Beleren,→ "+other+",→ "+other {
		fail("they attack %s", at)
	}
	fmt.Println("attacked by groups")

	stage(addr, where, 6, first, map[string][]string{"Tester": {"Hill Giant", "Grizzly Bears", "Giant Spider", "Foriysian Interceptor"}, "front": {"Serra Angel", "Boggart Brute", "Centaur Courser"}},
		func(seat, card map[string]int) (int, []any) {
			var l []any
			for _, n := range []string{"Serra Angel", "Boggart Brute", "Centaur Courser"} {
				l = append(l, map[string]any{"card": map[string]any{"k": "c", "i": card["front "+n]}, "at": map[string]any{"k": "p", "i": seat["Tester"]}})
			}
			return seat[first], l
		})
	says("creatures, then the attacker they should block")
	tap(mine("Grizzly Bears"))
	tap(theirs("Boggart Brute"))
	wait(theirs("Boggart Brute") + `.querySelector('.aim')?.textContent==='needs 2'`)
	says("2 or more creatures")
	tap(mine("Hill Giant"))
	tap(mine("Giant Spider"))
	says("2 creatures")
	tap(theirs("Serra Angel")) // which only the Spider can block
	wait(`/Hill Giant can’t block Serra Angel/.test(document.body.innerText)`)
	says("1 creature")
	shot("combat-blocks")
	tap(theirs("Boggart Brute"))
	wait(`!` + theirs("Boggart Brute") + `.querySelector('.aim')`)
	for _, n := range []string{"Boggart Brute", "Centaur Courser"} { // one that may block two
		tap(mine("Foriysian Interceptor"))
		tap(theirs(n))
	}
	tap(mine("Hill Giant")) // takes its block back
	click("Block with 3")
	wait(`document.querySelectorAll('.lines line').length>=4`)
	wait(`!/should block/.test(document.querySelector('.prompt').textContent)`)
	fmt.Println("blocked by groups")
}
