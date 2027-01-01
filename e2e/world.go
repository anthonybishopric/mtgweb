package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os/exec"
	"strings"
	"time"
)

// world sets out in a world that somebody else shares, meets them there and enters their event.
func world(addr, where string) {
	jar, _ := cookiejar.New(nil)
	other := &http.Client{Jar: jar}
	post := func(path, body string) string {
		r, err := other.Post("http://"+addr+path, "application/json", strings.NewReader(body))
		if err != nil {
			fail("%v", err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != 200 {
			fail("%s: %s", path, b)
		}
		return string(b)
	}
	sql := func(q string) {
		if b, err := exec.Command("sqlite3", where, "PRAGMA busy_timeout = 5000; "+q).CombinedOutput(); err != nil {
			fail("%v: %s", err, b)
		}
	}
	post("/api/session", `{"name":"Ada"}`)
	post("/api/adventure/new", `{"level":"Easy","mode":"Constructed","color":"U","hero":"elf_f","share":true}`)
	post("/api/adventure/dungeon", `{"do":"leave"}`)
	var a struct {
		Save struct {
			Realm string
			X, Y  float64
		}
	}
	json.Unmarshal([]byte(post("/api/adventure/move", `{"all":true}`)), &a)
	code := a.Save.Realm

	js(`location.href='/world/` + code + `'`)
	wait(`/Ada is there already/.test(document.body.innerText)&&document.querySelector('input[value=R]')`)
	shot("world-join")
	js(`document.querySelector('input[value=R]').click()`)
	click("Set out")
	wait(`document.querySelector('.under .speech:not([hidden]) button')`)
	hear()
	click("Leave")
	wait(`document.querySelector('.over:not(.under) .world')`)
	time.Sleep(time.Second)
	hear()
	// Ada walks about close by.
	step := func(dx int) {
		b, _ := json.Marshal(map[string]any{"x": a.Save.X + float64(dx), "y": a.Save.Y})
		post("/api/adventure/move", string(b))
	}
	step(20)
	time.Sleep(time.Second)
	step(40)
	js(`window.met=[];window.plain=window.fetch;window.fetch=(...x)=>window.plain(...x).then(r=>{if(/adventure.move/.test(x[0]))r.clone().json().then(m=>window.met.push(m));return r})`)
	wait(`window.met.some(m=>m.with?.[0]?.name==='Ada')`) // although nobody walks here
	time.Sleep(1500 * time.Millisecond)
	shot("world-map")
	// She enters an event and looks for company.
	sql(`UPDATE players SET adventure = CAST(json_set(CAST(adventure AS TEXT), '$.gold', 9000) AS BLOB) WHERE adventure IS NOT NULL;
UPDATE players SET adventure = CAST(json_set(CAST(adventure AS TEXT), '$.contest', json('{"kind":"draft","set":"FDN","inn":"Ox","pod":"e2e-event"}')) AS BLOB) WHERE name = 'Ada';`)
	post("/api/adventure/event", `{"do":"friends"}`)
	click("Players")
	at("/adventure/world", `document.querySelectorAll('.dwellers li').length===2&&/with Ada/.test(document.body.innerText)`)
	shot("world-players")
	if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the page of the world is too wide")
	}
	click("Enter for 3,000 gold")
	at("/friend/", `document.querySelectorAll('.seat').length>1&&/Ada/.test(document.querySelector('.seats').innerText)`)
	shot("world-lobby")
	js(`location.href='/adventure/event'`)
	at("/adventure/event", `/You have entered it/.test(document.body.innerText)`)
	shot("world-event")
	click("Withdraw")
	at("/adventure", `document.querySelector('.hud')&&/9000/.test(document.querySelector('.hud').innerText)`)
	js(`location.href='/'`)
	wait(`/Shared with Ada/.test(document.querySelector('.home')?.innerText)`)
	shot("world-home")
	// One of their own, with a link to send.
	click("New adventure")
	wait(`document.querySelector('input[name=share][value="1"]')`)
	js(`document.querySelector('input[name=share][value="1"]').click()`)
	shot("world-new")
	click("Set out")
	at("/adventure/world", `/\/world\/\w{10}$/.test(document.querySelector('#link')?.value)`)
	shot("world-link")
	// The link to one that the player is in goes on there.
	js(`location.href='/world/` + code + `'`)
	at("/adventure", `document.querySelector('.hud')&&/9000/.test(document.querySelector('.hud').innerText)`)
}
