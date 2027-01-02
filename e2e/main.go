// Command e2e plays the game in a real browser, the way a simple person would:
// it takes what the computer advises, plays what glows, attacks with everything
// and blocks nothing. It fails on any error on the page.
//
//	make e2e                    a draft, then two games of its first match
//	make e2e ARGS=adventure     an adventure's first duel, and a character brought over from Forge
//	make e2e ARGS=floors        whether a tap leads to every sign, shop and door of the adventure
//	make e2e ARGS=commander     a draft of the Commander cube, then one game
//	make e2e ARGS="-phone commander"
//	make e2e ARGS=constructed   an imported Commander deck: fixing it, and a game against a precon
//	make e2e ARGS=sky           werewolves, until night falls
//	make e2e ARGS=people        a game against somebody who does not show up
//	make e2e ARGS=pod           a draft with three others and its tournament; "-cube pod" for a cube
//	make e2e ARGS=long          two people get ready for a longplay draft, close it, and draft in turns
//	make e2e ARGS=pair          two browsers meet in a lobby and draft, one of them after its connection died
//	make e2e ARGS=watch         somebody watches a game through a link
//	make e2e ARGS=admin         the page of the person who runs the server
//	make e2e ARGS=combat        attacks and blocks with groups of creatures, at a table of three
//	make e2e ARGS=table         a game of four; "-others 2 table" for three
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/anthonybishopric/mtgweb/adventure/forge/forgetest"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

var (
	ctx     context.Context
	out     = flag.String("out", filepath.Join(os.TempDir(), "mtgweb-e2e"), "folder for screenshots")
	chrome  = flag.String("chrome", "", "browser to run, if it is not found by itself")
	db      = flag.String("db", "", "database to use, such as a postgres:// address; a new file if empty")
	phone   = flag.Bool("phone", false, "use a screen the size of a phone's")
	others  = flag.Int("others", 3, "how many opponents there are at the table")
	cube    = flag.Bool("cube", false, "draft a cube with others")
	picture = flag.String("picture", "", "with floors: take a screenshot of the towns whose map has this in its name")
	faults  int
)

// stops are run before leaving, however that happens: a server left behind would
// be the one that the next run tests.
var stops []func()

func leave(code int) {
	for _, f := range stops {
		f()
	}
	os.Exit(code)
}

func fail(format string, a ...any) {
	log.Printf(format, a...)
	leave(1)
}

func js(s string) string {
	var v any
	if err := chromedp.Run(ctx, chromedp.Evaluate(s, &v, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) })); err != nil {
		fail("%v\n%s", err, s)
	}
	return fmt.Sprint(v)
}

func shot(n string) {
	var b []byte
	if err := chromedp.Run(ctx, chromedp.ActionFunc(func(c context.Context) (err error) { b, err = page.CaptureScreenshot().Do(c); return })); err != nil {
		fail("%v", err)
	}
	os.WriteFile(filepath.Join(*out, n+".png"), b, 0o644)
}

// wait gives the page up to ten seconds to make an expression true.
func wait(cond string) {
	for range 100 {
		if js("!!("+cond+")") == "true" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	shot("stuck")
	fail("this never happened: %s\nthe page says: %.600s", cond, js("document.body.innerText"))
}

const button = `[...document.querySelectorAll('button')].find(b=>b.offsetParent&&!b.disabled&&b.textContent.includes(%q))`

func click(text string) {
	b := fmt.Sprintf(button, text)
	wait(b)
	js("(" + b + ").click()")
}

// move is one action of the simple person in a duel.
const move = `(()=>{
	const dl=document.querySelector('dialog[open]');
	if(dl&&[...dl.querySelectorAll('h2')].some(x=>/^(Victory|Defeat|A draw)$/.test(x.textContent)))return 'OVER '+dl.textContent;
	const p=document.querySelector('.prompt').textContent;
	if(dl){const c=dl.querySelector('.grid .card:not(.picked)');if(c&&(dl.querySelector('.main').disabled||!dl.querySelector('.picked'))){c.click();}
		dl.querySelector('.buttons button:not(:disabled)').click();return 'dialog '+p}
	const b=[...document.querySelectorAll('.ask .buttons button:not(:disabled):not(.leave)')];
	if(!b.length&&!document.querySelector('.can')||/^You are out/.test(p))return 'wait '+p;
	const all=b.find(x=>x.textContent==='Select all'); if(all){all.click();if(!window.stepped){window.stepped=1;return 'chose attackers'}document.querySelector('.ask .main').click();return 'attack'}
	if(!window.lit&&document.querySelector('.choosing .can:not(.picked)')){window.lit=1;return 'targets are lit'}
	if(/^Your main/.test(p)){const c=[...document.querySelectorAll('.zone .card.can'),...document.querySelectorAll('.hand:not(.opp) .card.can')].find(c=>!window.tried?.includes(c.dataset.id+p)); if(c){(window.tried??=[]).push(c.dataset.id+p);const z=c.closest('.zone');c.click();return (z?'command ':'play ')+c.getAttribute('aria-label')}}
	const m=[...document.querySelectorAll('.ask .main')].at(-1); // what is chosen looks like it too, but comes before
	const more=m?.disabled&&b.find(x=>!x.matches('.main,.quiet')); if(more){more.click();return p+' > '+more.textContent}
	if(m&&!m.disabled){m.click();return p+' > '+m.textContent}
	const t=document.querySelector('.can.harm:not(.mine,.chip,.picked)')||document.querySelector('.can.mine:not(.picked)')||document.querySelector('.player.can')||document.querySelector('.can:not(.picked,.chip)');
	if(t){t.click();return p+' > picked'}
	b[0]?.click();return p+' > '+b[0]?.textContent;
})()`

// duel plays a game to its end.
func duel(name string) {
	wait(`document.querySelector('.prompt')`)
	last, still := "", 0
	tapped := false
	for i := 0; i < 1500; i++ {
		tapped = tapped || byHand()
		r := js(move)
		if r != last {
			fmt.Println(" ", r)
			still = 0
		} else if still++; still > 60 && name != "table" || still > 400 {
			shot("stuck")
			fail("stuck at %q", r)
		}
		last = r
		time.Sleep(200 * time.Millisecond)
		if strings.HasPrefix(r, "dialog You are out") {
			shot(name + "-out")
		}
		switch r {
		case "chose attackers", "targets are lit":
			seen(name, r)
		}
		if i == 20 || i == 80 || name == "table" && i%120 == 0 {
			shot(fmt.Sprintf("%s-%d", name, i))
		}
		if i == 60 && name != "table" && !strings.HasPrefix(name, "pod") && js(`!document.querySelector('dialog')`) == "true" {
			floating(name)
		}
		if i == 80 && *phone {
			menu(name)
		}
		if strings.HasPrefix(r, "OVER") {
			told = js(`[...document.querySelectorAll('.log li')].map(x=>x.textContent).join(' | ')`)
			fmt.Println("LOG", told)
			shot(name + "-over")
			if !tapped {
				fmt.Println("there was no land to tap by hand") // it happens
			}
			click("Continue")
			return
		}
	}
	fail("the duel does not end")
}

// seen looks at what is chosen on the table, and at where the answer is given.
func seen(name, what string) {
	time.Sleep(700 * time.Millisecond) // for the cards to have moved
	where := `.strip:not([hidden])`
	if *phone {
		where = `aside .ask`
	}
	check := `[...document.querySelectorAll('.row .going')].some(c=>parseFloat(getComputedStyle(c).top)<0)`
	if what == "targets are lit" {
		check = `getComputedStyle(document.querySelector('.choosing .can')).animationName==='beckon'`
	}
	if js(check+`&&!!document.querySelector('`+where+` .prompt')`) != "true" {
		shot("stuck")
		fail("%s, but it does not show", what)
	}
	shot(name + "-" + strings.Fields(what)[0])
}

// byHand taps a basic land for mana and takes it back, if it is the time for it.
func byHand() bool {
	const land = `[...document.querySelectorAll('.lands')].at(-1).querySelectorAll('.card.tap:not(.can)')`
	const lands = `[...` + land + `].filter(c=>/^(Plains|Island|Swamp|Mountain|Forest)/.test(c.textContent.trim()))`
	const pips = `document.querySelectorAll('.edge.own .floating:not([hidden]) .pip').length`
	id := js(`!document.querySelector('dialog')&&/^Your main/.test(document.querySelector('.prompt').textContent)&&!` + pips + `&&` + lands + `.find(c=>!c.classList.contains('tapped'))?.dataset.id||''`)
	if id == "" || id == "false" {
		return false
	}
	card := `document.querySelector('.card[data-id="` + id + `"]')`
	js(card + `.click()`)
	wait(pips + `===1&&` + card + `.matches('.tapped.tap')`)
	shot("by-hand")
	js(card + `.click()`)
	wait(pips + `===0&&` + card + `.matches('.tap:not(.tapped)')`)
	fmt.Println("tapped a land by hand, and took it back")
	return true
}

// floating looks at mana that is not spent yet, and at cards that are only
// remembered. It takes luck to have either, so the page is told of some.
func floating(name string) {
	const pools = `[...document.querySelectorAll('.floating:not([hidden])')]`
	js(`(()=>{const p=JSON.parse;window.unfloat=()=>{JSON.parse=p};JSON.parse=(...a)=>{const r=p(...a);if(r?.view?.state&&!r.ai)r.view.state.players.forEach((x,i)=>{x.pool=i?[0,1,0,0,0,7]:[0,0,3,0,1,0];const s=r.view.state,me=r.view.you,d=s.cards.find(c=>c.def&&c.own===me)?.def;if(d){s.cards[x.lib.at(-1)].def=d;s.cards[x.lib[0]].def=d;if(i!==me&&x.hand.length)s.cards[x.hand[0]].def=d}});return r}})()`)
	for range 100 { // the next thing that happens shows it
		if js(pools+`.length===2`) == "true" {
			break
		}
		if strings.HasPrefix(js(move), "OVER") { // too soon to see any
			js(`window.unfloat()`)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	wait(pools + `.length===2`)
	time.Sleep(2 * time.Second) // for "Your turn" to go by
	if got := js(pools + `.map(x=>x.textContent).join(' ')`); got != "ManaU7×C Mana3×BG" {
		fail("floating mana reads %q", got)
	}
	if js(`!!document.querySelector('dialog')||`+pools+`.every(x=>{const r=x.getBoundingClientRect(),e=document.elementFromPoint(r.left+r.width/2,r.top+r.height/2);return r.left>=0&&r.right<=innerWidth&&x.contains(e)&&![...document.querySelectorAll('.row .card')].some(c=>{const q=c.getBoundingClientRect();return q.left<r.right-2&&q.right>r.left+2&&q.top<r.bottom-2&&q.bottom>r.top+2})})`) != "true" {
		shot("stuck")
		fail("the floating mana is out of sight or over a card")
	}
	shot(name + "-floating")
	if js(`!document.querySelector('dialog')`) == "true" {
		if *phone {
			js(`document.querySelector('.more').click()`)
			click("Known in library") // and how many
		} else {
			js(`document.querySelectorAll('.pile.lib')[1].click()`)
		}
		wait(`[...document.querySelectorAll('dialog')].at(-1).querySelectorAll('.ware .card').length>=2`) // more if the player has put cards there
		shot(name + "-known")
		js(`[...document.querySelectorAll('dialog')].reverse().forEach(d=>d.close())`)
		fmt.Println("saw known cards")
	}
	js(`window.unfloat()`)
	fmt.Println("saw floating mana")
}

// at waits for an address and something on its screen.
func at(path, what string) {
	wait("location.pathname.startsWith(" + fmt.Sprintf("%q", path) + ")&&" + what)
}

func reload() {
	js(`window.old=true`)
	chromedp.Run(ctx, chromedp.Reload())
	wait(`!window.old&&document.querySelector('#app').children.length`)
}

// addresses goes to and fro with the browser's own buttons, from the first pack of a draft.
func addresses() {
	const pack = `document.querySelectorAll('.draft .grid .card').length`
	n := js(pack)
	at("/pod/", pack+"==="+n)
	reload()
	at("/pod/", pack+"==="+n)
	js(`history.back()`)
	wait(`document.querySelector('.set')&&!location.pathname.startsWith('/pod')`)
	js(`history.back()`)
	wait(`location.pathname==='/'&&document.querySelector('.home .menu')`)
	js(`history.forward()`)
	wait(`document.querySelector('.set')`)
	js(`history.forward()`)
	at("/pod/", pack+"==="+n)
	wait(`document.querySelector('.tip')`)
	js(`history.pushState({n:history.state.n+1,from:location.pathname},'','/nothing/at-all')`)
	js(`history.replaceState(null,'','/nowhere')`)
	reload()
	wait(`location.pathname==='/'&&document.querySelector('.home .menu')`)
	js(`history.back()`)
	at("/pod/", pack+"==="+n)
	wait(`document.querySelector('.tip')`)
	fmt.Println("went to and fro")
}

// midgame leaves a duel with the browser's button and comes back to it, and then
// refreshes the page.
func midgame() {
	at("/game/", `document.querySelector('.ask .buttons button')`)
	game := js(`location.pathname`)
	js(`history.back()`)
	at("/pod/", `document.querySelector('.next')`)
	js(`history.forward()`)
	at(game, `document.querySelector('.ask .buttons button')`)
	reload()
	at(game, `document.querySelector('.ask .buttons button')`)
	fmt.Println("left a duel and came back")

	// The connection dies without a sign, as when a phone changes networks. What
	// is clicked then still counts, once.
	time.Sleep(time.Second)
	const asked = `document.querySelector('.prompt').textContent`
	wait(`document.querySelector('.ask .buttons button')`)
	before := js(asked)
	js(`window.n=sockets.length;(s=>{s.send=()=>{};s.onmessage=null})(sockets.at(-1));document.querySelector('.ask .buttons button').click()`)
	for range 2 { // eight seconds go by before the page gives up
		time.Sleep(5 * time.Second)
	}
	wait(fmt.Sprintf(`sockets.length>n&&document.querySelector('.ask .buttons button, .hand .card.can')&&%s!==%q`, asked, before))
	fmt.Println("a click outlived its connection:", before, ">", js(asked))
}

// touch moves fingers.
func touch(t input.TouchType, at ...*input.TouchPoint) {
	if err := chromedp.Run(ctx, input.DispatchTouchEvent(t, at)); err != nil {
		fail("%v", err)
	}
}

// hold rests a finger on something: it must show the card large until the
// next tap, and neither letting go nor that tap may click it.
func hold(what, name string) {
	var x, y float64
	at := `(()=>{const r=` + what + `.getBoundingClientRect();return %s})()`
	fmt.Sscan(js(fmt.Sprintf(at, "r.left+r.width/2")), &x)
	fmt.Sscan(js(fmt.Sprintf(at, "r.top+r.height/2")), &y)
	js(`window.clicks=0;window.onclick=()=>{window.clicks++}`)
	const shown = `!document.querySelector('#preview').hidden&&document.querySelector('#preview').getBoundingClientRect().height>0`
	touch(input.TouchStart, &input.TouchPoint{X: x, Y: y})
	wait(shown)
	wait(`document.querySelector('#preview .photo')`) // the printed card has loaded
	shot(name)
	touch(input.TouchEnd)
	time.Sleep(600 * time.Millisecond)
	if js(shown) != "true" {
		fail("the large card goes when the finger does")
	}
	touch(input.TouchStart, &input.TouchPoint{X: x, Y: y}) // which only closes it
	touch(input.TouchEnd)
	wait("!(" + shown + ")")
	time.Sleep(400 * time.Millisecond)
	if n := js(`window.clicks+document.querySelectorAll('.card.picked').length`); n != "0" {
		fail("holding a card clicked it")
	}
	touch(input.TouchStart, &input.TouchPoint{X: x, Y: y}) // a tap still does
	touch(input.TouchEnd)
	wait(`window.clicks===1`)
	fmt.Println("held a card:", name)
}

// steady looks at a card of the hand that was tapped, or is under the mouse: it must not move, nor be
// put in anew, when the page hears how the game stands. That happens with every new connection.
func steady() {
	const card = `document.querySelectorAll('.hand:not(.opp) .card')[1]`
	wait(card + `&&!document.querySelector('.hand .card:not([data-id])')`)
	time.Sleep(time.Second) // until they have been dealt
	var x, y float64
	fmt.Sscan(js(card+`.getBoundingClientRect().left+12`), &x)
	fmt.Sscan(js(card+`.getBoundingClientRect().top+40`), &y)
	up := "0"
	if *phone {
		touch(input.TouchStart, &input.TouchPoint{X: x, Y: y})
		touch(input.TouchEnd)
	} else {
		if js(`matchMedia('(hover: hover) and (pointer: fine)').matches`) == "true" { // a machine without a mouse says no
			up = "-14"
		}
		if err := chromedp.Run(ctx, input.DispatchMouseEvent(input.MouseMoved, x, y)); err != nil {
			fail("%v", err)
		}
	}
	time.Sleep(600 * time.Millisecond)
	js(`(()=>{const c=` + card + `,at=()=>(parseFloat(getComputedStyle(c).translate.split(' ')[1])||0)+' '+Math.round(c.getBoundingClientRect().left);
		window.spots=new Set();window.put=0;new MutationObserver(l=>{window.put+=l.length}).observe(c.parentElement,{childList:true});
		(function look(){spots.add(at());window.looks=(window.looks||0)+1;requestAnimationFrame(look)})()})()`)
	for range 3 {
		js(`window.n=sockets.length;sockets.at(-1).close()`)
		wait(`sockets.length>n&&sockets.at(-1).readyState===1`)
		time.Sleep(time.Second)
	}
	if got := js(`[...spots].map(s=>s.split(' ')[0]).join()+' '+spots.size+' '+window.put`); got != up+" 1 0" {
		fail("a card of the hand is restless: %s, in %s; it was put in anew %s times", got, js(`[...spots].join(' | ')`), js(`window.put`))
	}
	if !*phone {
		if err := chromedp.Run(ctx, input.DispatchMouseEvent(input.MouseMoved, 5, 5)); err != nil {
			fail("%v", err)
		}
	}
	fmt.Println("a card stays in its place, looked at", js(`window.looks`), "times")
}

// drawers opens what a draft keeps out of the way on a phone, one at a time, and
// taps the pack to close it.
func drawers() {
	const open = `[...document.querySelectorAll('.pool,.hints')].filter(x=>x.getClientRects().length).map(x=>x.id).join()`
	const tab = `document.querySelectorAll('.draft .tab')[%d].click()`
	wait(open + `===''&&document.querySelector('.pack').clientHeight>innerHeight*.7`)
	js(fmt.Sprintf(tab, 0))
	wait(open + `==='draft-pool'`)
	shot("drawer")
	js(fmt.Sprintf(tab, 1))
	wait(open + `==='draft-hints'`)
	js(`document.querySelector('.pack').click()`)
	wait(open + `===''`)
	fmt.Println("opened the drawers")
}

// draft goes through a draft until there is a match to play. n is how many cards
// it takes at a time.
func draft(menu string, n int) {
	click(menu)
	wait(`document.querySelector('.set')`)
	shot("sets")
	click("Open the first pack")
	wait(`document.querySelector('.draft .grid .card')`)
	js(`document.querySelector('.draft input[type=checkbox]').click()`)
	js(`document.querySelectorAll('.draft input[type=checkbox]')[1].click()`)
	wait(`document.querySelector('.tip')&&document.querySelector('.rating')`)
	shot("pack")
	addresses()
	if *phone {
		drawers()
		hold(`document.querySelector('.draft .grid .card')`, "hold-draft")
		js(`document.querySelector('.draft .grid .card.picked')?.click()`)
	}
	picks := 0
	for ; js("!!document.querySelector('.draft')") == "true"; picks++ {
		wait(`document.querySelector('.tip')||!document.querySelector('.draft')`)
		if picks == 20 {
			shot("pick-20")
		}
		js(fmt.Sprintf(`window.had=document.querySelector('.pool h2')?.textContent;[...document.querySelectorAll('.tip')].slice(0,%d).forEach(t=>t.parentElement.click());document.querySelector('.draft .bar .main')?.click()`, n))
		wait(`document.querySelector('.pool h2')?.textContent!==window.had`)
	}
	fmt.Println("picked", picks, "cards")
	wait(`document.querySelector('.decks')`)
	click("Build it for me")
	time.Sleep(500 * time.Millisecond)
	shot("deck")
	click("Play this deck")
	at("/pod/", `/Round 1 of 3/.test(document.querySelector('.next')?.textContent)&&document.querySelectorAll('.standings tbody tr').length===8&&document.querySelector('.rivals')`)
	shot("ready")
	if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the tournament is too wide")
	}
	// A deck that was changed is not lost without a question.
	click("Change your deck")
	at("/event/", `location.pathname.endsWith('/deck')&&document.querySelector('.decks .cards button')`)
	js(`window.asked=0;window.confirm=()=>{window.asked++;return window.asked>1};document.querySelector('.decks .cards button').click();history.back()`)
	wait(`window.asked===1&&location.pathname.endsWith('/deck')&&document.querySelector('.decks')`)
	time.Sleep(300 * time.Millisecond)
	js(`history.back()`)
	wait(`window.asked===2&&!document.querySelector('.decks')`)
	at("/pod/", `document.querySelector('.next .main')`)
	unready()
	js(`document.querySelector('.next .main').click()`)
	midgame()
}

// unready checks that nobody stays ready while they change their deck. The opponent is made out to be
// a person who is still building, in what the server says to the page.
func unready() {
	js(`(()=>{const plain=fetch;window.sure=false;sockets.forEach(s=>s.onmessage=s.onclose=null);window.WebSocket=class{close(){}send(){}};
		window.fetch=async(u,o)=>{if(!/api.pod/.test(u))return plain(u,o);const b=JSON.parse(o.body);if('ready' in b)window.sure=b.ready;
			const v=await plain(u,{...o,body:'{}'}).then(r=>r.json()),m=v.rounds.at(-1).find(m=>m.seats.includes(v.you)),me=m.seats.indexOf(v.you);
			Object.assign(v.seats[m.seats[1-me]],{person:true,busy:true,name:'Sean'});m.ready[me]=window.sure;return new Response(JSON.stringify(v))}})()`)
	wait(`[...document.querySelectorAll('button')].some(b=>b.textContent==='I’m ready')`) // which the page asks for now and then
	click("I’m ready")
	wait(`/Waiting for Sean, who is still building/.test(document.querySelector('.next').textContent)`)
	shot("pod-sure")
	click("Change your deck")
	at("/event/", `location.pathname.endsWith('/deck')&&document.querySelector('.decks .cards button')&&!window.sure&&/not ready any more/.test(document.querySelector('#toast').textContent)`)
	shot("pod-unready")
	reload()
	wait(`document.querySelector('.decks .cards button')`)
	js(`history.back()`)
	at("/pod/", `document.querySelector('.next .main')`)
}

func commander() {
	draft("Commander cube draft", 2)
	wait(`document.querySelector('.zone .card')`)
	if *phone {
		time.Sleep(time.Second)
		hold(`document.querySelector('.hand:not(.opp) .card')`, "hold-hand")
		hold(`document.querySelector('.edge:first-child .zone .card')`, "hold-commander")
		// Above a dialog, too.
		js(`(async()=>{const u=await import('/js/util.js'),c=await import('/js/cards.js');await c.fetchFaces(['Command Tower']);window.test=u.dialog(c.cardButton('Command Tower',{}))})()`)
		hold(`document.querySelector('dialog .card')`, "hold-dialog")
		js(`window.test.close()`)
	}
	duel("commander")
	const result = `document.querySelector('.next h2')?.textContent||''`
	wait(result)
	shot("event")
	fmt.Println(js(result))
	if *phone { // where giving up is in the menu
		for n := 2; n < 4; n++ {
			wait(fmt.Sprintf(`/^Round %d of 3: you play/.test(%s)`, n, result)) // the computer players are quick
			js(`document.querySelector('.next .main').click()`)
			wait(`document.querySelector('.ask .buttons button')`)
			js(`window.confirm=()=>true;document.querySelector('.more').click()`)
			wait(`document.querySelector('.menu-duel .opts')`)
			click("Concede")
			wait(`[...document.querySelectorAll('dialog h2')].some(x=>x.textContent==='Defeat')&&!document.querySelector('.menu-duel')&&document.querySelector('aside .opts')`)
			click("Continue")
			wait(`location.pathname.startsWith('/deck/')||` + result)
		}
		at("/deck/", `document.querySelector('.mark.solo')&&/won the draft/.test(document.querySelector('.next').textContent)&&document.querySelectorAll('.standings tbody tr').length===8&&document.querySelectorAll('.pairs li').length===12`)
		shot("event-over")
		fmt.Println(js(`document.querySelector('.standings').innerText`))
	}
	past()
}

// menu looks at what a phone has no room for, in the middle of a game.
func menu(name string) {
	if js(`!!document.querySelector('dialog')`) == "true" {
		return
	}
	js(`document.querySelector('.more').click()`)
	wait(`document.querySelector('.menu-duel .log li')`)
	shot(name + "-menu")
	js(`document.querySelectorAll('.sides2 button')[1].click()`)
	wait(`document.querySelectorAll('dialog').length===2`)
	shot(name + "-grave")
	js(`document.querySelectorAll('dialog')[1].close();document.querySelector('.menu-duel').close()`)
	wait(`!document.querySelector('.menu-duel')&&document.querySelector('aside .log li')`)
	fmt.Println("looked at the menu")
}

// past looks at the deck that was just played, from the list of all.
func past() {
	click("Back")
	click("Past drafts")
	wait(`document.querySelector('.past button .mark.solo')`)
	shot("past")
	fmt.Println(js(`document.querySelector('.past').innerText`))
	js(`document.querySelector('.past button').click()`)
	wait(`document.querySelector('.cols.deck .cards button')`)
	shot("past-deck")
	// Another game with this deck, against somebody from the table.
	js(`document.querySelector('details:has(.rivals)')?.setAttribute('open','');document.querySelector('.rivals li:nth-child(4) button').click()`)
	wait(`document.querySelector('.ask .buttons button')`)
	reload()
	at("/game/", `document.querySelector('.ask .buttons button')`)
	js(`history.back()`)
	at("/deck/", `document.querySelector('.rivals')`)
	shot("rivals")
	click("Return to the game")
	wait(`document.querySelector('.ask .buttons button')`)
	fmt.Println("played the table")
}

func limited() {
	draft("Draft and sealed", 1)
	duel("game-1")
	wait(`document.querySelector('.next')`)
	shot("event")
	js(`window.tried=[]`)
	js(`document.querySelector('.next .main').click()`)
	duel("game-2")
	wait(`document.querySelector('.next h2')`)
	fmt.Println(js(`document.querySelector('.next').innerText`))
	past()
	replay()
}

var told string // the log of the game played last

// replay watches the last finished game again, to and fro.
func replay() {
	js(`location.href='/'`)
	at("/", `document.querySelector('.menu')`)
	click("Past games")
	at("/games", `document.querySelector('.menu button')`)
	shot("past-games")
	// The filter keeps to one part of the site, and the way back from a replay leads to it.
	js(`location.href='/games/friends'`)
	at("/games/friends", `document.querySelector('.areas')&&!document.querySelector('.menu button')`)
	js(`[...document.querySelectorAll('.areas button')].find(b=>/Drafts on your own/.test(b.textContent)).click()`)
	at("/games/solo", `document.querySelector('.menu button')&&/Drafts on your own [1-9]/.test(document.querySelector('.areas [aria-pressed=true]').textContent)`)
	// One that is kept is among the kept ones.
	js(`document.querySelector('.menu .end').click()`)
	wait(`document.querySelector('.menu .end')?.textContent==='★'&&/Kept 1/.test(document.querySelector('.areas').textContent)`)
	shot("past-games-solo")
	js(`[...document.querySelectorAll('.areas button')].find(b=>/^Kept/.test(b.textContent)).click()`)
	at("/games/kept", `document.querySelectorAll('.menu .end').length===1`)
	fmt.Println(js(`document.querySelector('.menu button').innerText`))
	js(`document.querySelector('.menu button').click()`)
	const now, title = `+document.querySelector('.reel input')?.value`, `document.querySelector('.prompt').textContent`
	at("/replay/", `document.querySelector('.reel')&&`+title+`==='Opening hands'`)
	wait(`[...document.querySelectorAll('.opts label')].find(l=>/Keep this replay/.test(l.textContent))?.querySelector('input').checked`)
	press := func(name string) { js(fmt.Sprintf(`document.querySelector('.reel [title="%s"]').click()`, name)) }
	press("Next turn")
	wait(`/^Turn 1:/.test(` + title + `)`)
	press("Next turn")
	wait(`/^Turn 2:/.test(` + title + `)`)
	two := js(now)
	press("Next move")
	wait(now + `>` + two)
	press("Back a move")
	wait(now + `==` + two)
	press("Play")
	wait(now + `>` + two + `+3`)
	press("Pause")
	time.Sleep(1500 * time.Millisecond)
	still := js(now)
	time.Sleep(1500 * time.Millisecond)
	if js(now) != still {
		fail("it does not pause")
	}
	js(`(()=>{const r=document.querySelector('.reel input');r.value=Math.floor(r.max*.6);r.dispatchEvent(new Event('input'))})()`)
	wait(now + `>` + still + `&&document.querySelectorAll('.table .card').length>8`)
	time.Sleep(700 * time.Millisecond)
	shot("replay")
	if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the replay is too wide")
	}
	backs := `[...document.querySelectorAll('.hand.opp .card')].filter(c=>c.textContent).length`
	// A card that the opponent has shown, as after a search, stays open, and so does one that came from where all could see it.
	// The log of a replay begins where one jumped from, so what the whole game told counts.
	if n := js(backs); n != "0" && !regexp.MustCompile(` shows | goes? from [^|]* to hand`).MatchString(told) {
		fail("%s cards of the opponent are open", n)
	}
	if *phone {
		js(`document.querySelector('.more').click()`)
		wait(`document.querySelector('.menu-duel select')`)
		shot("replay-menu")
	}
	js(`[...document.querySelectorAll('label')].find(l=>/All hands open/.test(l.textContent)).querySelector('input').click()`)
	wait(`!document.querySelector('.hand.opp .card')||` + backs + `>0`)
	mine := js(`document.querySelector('.edge.own .who').textContent`)
	js(`(()=>{const s=document.querySelector('.opts select');s.value='1';s.dispatchEvent(new Event('change'))})()`)
	wait(fmt.Sprintf(`document.querySelector('.edge.own .who').textContent!==%q`, mine))
	if *phone {
		js(`document.querySelector('.menu-duel').close()`)
	}
	time.Sleep(500 * time.Millisecond)
	shot("replay-other")
	js(`(()=>{const r=document.querySelector('.reel input');r.value=r.max;r.dispatchEvent(new Event('input'))})()`)
	wait(`/wins|draw/.test(` + title + `)&&!document.querySelector('dialog')`)
	shot("replay-end")
	fmt.Println("watched a replay:", js(title))
}

// press presses a key on the page.
func press(key string) {
	js(fmt.Sprintf(`dispatchEvent(new KeyboardEvent('keydown',{key:%q}));1`, key))
}

func adventure(where string) {
	wait(`document.querySelector('.home')?.textContent.includes('Import from Forge')`)
	shot("home-adventure")
	click("New adventure")
	wait(`document.querySelector('input[value=G]')`)
	js(`document.querySelector('input[value=G]').click()`)
	time.Sleep(300 * time.Millisecond)
	shot("new")
	click("Set out")
	// The story begins in a cave, with somebody who has something to say.
	wait(`document.querySelector('.under .speech:not([hidden]) button')`)
	time.Sleep(time.Second)
	shot("story")
	hear()
	wait(`document.querySelector('.tracker:not([hidden])')`)
	shot("story-cave")
	click("Leave")
	wait(`document.querySelector('.over:not(.under) .world')`)
	time.Sleep(1500 * time.Millisecond)
	hear()
	time.Sleep(1500 * time.Millisecond)
	shot("map")
	// Forge's keys: a large map, the deck, the items, the quests, the way back, and the menu.
	press("m")
	wait(`document.querySelector('.mini.large')`)
	time.Sleep(300 * time.Millisecond)
	shot("map-large")
	press("Escape")
	wait(`!document.querySelector('.mini.large')`)
	for key, page := range map[string]string{"e": "deck", "i": "items"} {
		press(key)
		at("/adventure/"+page, `!document.querySelector('.world')&&document.querySelector('[data-key=escape]')`)
		press("Escape")
		at("/adventure", `document.querySelector('.world')`)
	}
	press("Escape")
	at("/", `document.querySelector('.home')`)
	click("Continue your adventure")
	at("/adventure", `document.querySelector('.world')`)
	press("q")
	at("/adventure/quests", `document.querySelector('.thing.worn')`)
	shot("quests")
	press("Escape")
	at("/adventure", `document.querySelector('.world')`)
	time.Sleep(500 * time.Millisecond)
	// The pictures are there: the heroes' and the scenery's. A build that could not fetch them has none.
	if got := js(`(async()=>{const a=await(await fetch('/forge-art/atlas.json')).json(),i=new Image();i.src='/forge-art/'+a.dwarf_f.img;await i.decode();const t=await(await fetch('/forge-art/tiles.json')).json();return i.naturalWidth>0&&!!a.decor.f.WoodTree&&t.cells['main.png'].length>1000})().catch(e=>String(e))`); got != "true" {
		fail("the sprites are missing: %s", got)
	}
	js(`fetch('/api/adventure').then(r=>r.json()).then(a=>fetch('/api/adventure/duel',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({roam:a.save.roam[0].id,x:a.save.x,y:a.save.y})})).then(()=>1)`)
	reload()
	at("/game/", `document.querySelector('.prompt')`)
	duel("duel")
	wait(`document.querySelector('.world')`)
	time.Sleep(time.Second)
	at("/adventure", `history.length<9`)
	shot("after")
	js(`document.querySelector('dialog')?.close()`)
	wait(`document.querySelector('.deckname small').textContent==='First deck'`)
	click("Deck")
	at("/adventure/deck", `document.querySelector('.decks')`)
	reload()
	at("/adventure/deck", `document.querySelector('.decks')`)
	// A second deck, which is begun and not finished, and then thrown away.
	shot("deck-one")
	click("New deck")
	wait(`document.querySelector('dialog[open]')`)
	shot("deck-new")
	click("Start empty")
	wait(`document.querySelector('.decks h1')?.textContent==='Deck 2'&&!document.querySelector('dialog')`)
	js(`document.querySelectorAll('.cols section')[1].querySelector('.cards button').click()`)
	wait(`/1 of 40 cards/.test(document.querySelector('.cols').textContent)`)
	shot("deck-empty")
	click("Save and close")
	at("/adventure", `document.querySelector('.deckname.short small')?.textContent==='Deck 2 (1 of 40)'`)
	time.Sleep(500 * time.Millisecond)
	shot("deck-short")
	click("Deck")
	at("/adventure/deck", `document.querySelector('.decks select')`)
	js(`window.confirm=()=>true`)
	click("Delete")
	wait(`document.querySelector('.decks h1')?.textContent==='First deck'&&!document.querySelector('.decks select')`)
	click("Close without saving")
	at("/adventure", `document.querySelector('.world')`)
	broughtOver()
	inside()
	capital()
	click("Menu")
	at("/", `document.querySelector('.home .menu')`)
	led()
	several()
}

// several goes from one adventure to another, which is as it was, and deletes one.
func several() {
	js(`location.href='/'`)
	at("/", `document.querySelector('.home .menu')`)
	click("Your adventures")
	at("/adventures", `document.querySelectorAll('.menu .end').length>1`)
	time.Sleep(300 * time.Millisecond)
	shot("adventures")
	js(`window.confirm=()=>true`)
	n := js(`document.querySelectorAll('.menu .end').length`)
	said := js(`(()=>{const t=document.querySelector('.menu .kept small').textContent;return /[\d,]+ gold/.exec(t)[0]})()`)
	js(`document.querySelector('.menu .kept button').click()`)
	at("/adventure", `document.querySelector('.world')`)
	js(`location.href='/adventures'`)
	at("/adventures", `document.querySelector('.menu button.main')?.textContent.includes(`+fmt.Sprintf("%q", said)+`)`)
	js(`window.confirm=()=>true`)
	js(`document.querySelector('.menu .end').click()`)
	wait(`document.querySelectorAll('.menu .end').length==` + n + `-1`)
}

// led begins another adventure with a commander, looks at the deck, and begins a duel.
func led() {
	js(`location.href='/adventure/new'`)
	wait(`document.querySelector('input[value=Commander]')`)
	js(`window.confirm=()=>true`)
	js(`document.querySelector('input[value=Commander]').click()`)
	js(`(()=>{const s=document.querySelector('#level');s.value='Easy';s.dispatchEvent(new Event('change'))})()`)
	wait(`/16 life and 500 gold/.test(document.querySelector('[role=status]').textContent)`)
	time.Sleep(300 * time.Millisecond)
	shot("new-commander")
	click("Set out")
	wait(`document.querySelector('.under .speech:not([hidden]) button')`)
	// Marks in what people say become colors, and other brackets stay.
	js(`import('/js/quests.js').then(({rich})=>{const p=document.querySelector('.under .speech p');p.replaceChildren(...rich('It says "{COLOR=red}KILL!{ENDCOLOR}" and [i]again[], {RAINBOW=2;2;1;0.8}SOON{ENDRAINBOW} [New Quest: x] {W}'));window.marked=1})`)
	wait(`window.marked&&document.querySelector('.under .speech p').textContent==='It says "KILL!" and again, SOON [New Quest: x] {W}'&&getComputedStyle(document.querySelector('.under .speech p span')).color==='rgb(255, 107, 94)'`)
	shot("marks")
	hear()
	click("Leave")
	wait(`document.querySelector('.over:not(.under) .world')`)
	time.Sleep(time.Second)
	hear()
	click("Deck")
	at("/adventure/deck", `/100 of 100/.test(document.querySelector('.decks')?.textContent)`)
	shot("deck-commander")
	js(`document.querySelector('.command .cards button').click()`)
	wait(`/99 of 100/.test(document.querySelector('.decks').textContent)`)
	click("Save and close")
	at("/adventure", `/choose one commander/.test(document.body.innerText)`)
	click("Deck")
	at("/adventure/deck", `document.querySelector('.star')`)
	js(`document.querySelector('.star').click()`)
	wait(`document.querySelector('.command .cards button')`)
	click("Save and close")
	at("/adventure", `document.querySelector('.deckname')`)
	js(`fetch('/api/adventure').then(r=>r.json()).then(a=>fetch('/api/adventure/duel',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({roam:a.save.roam[0].id,x:a.save.x,y:a.save.y})})).then(()=>1)`)
	reload()
	at("/game/", `document.querySelector('.prompt')`)
	time.Sleep(time.Second)
	shot("duel-commander")
}

// hear answers whoever speaks, as far as possible with yes.
func hear() {
	for range 30 {
		time.Sleep(300 * time.Millisecond)
		if js(`!!document.querySelector('.speech:not([hidden]) button')`) != "true" {
			return
		}
		fmt.Println("  TALK", js(`document.querySelector('.speech').innerText.replace(/\s+/g,' ').slice(0,200)`))
		js(`(()=>{const all=[...document.querySelectorAll('.speech button:not(:disabled)')],may=all.filter(b=>!/declin|reputation/i.test(b.textContent)),l=may.length?may:all;(l.find(b=>/accept|sure|yes|ok|will|deal/i.test(b.textContent)&&!/not/i.test(b.textContent))||l[0]).click()})()`)
	}
	fail("the talk does not end")
}

// tap touches the closest shop or the like on the map of a town, however far it is.
func tap(kind string) {
	js(`fetch('/api/adventure/dungeon',{method:'POST',headers:{'Content-Type':'application/json'},body:'{"do":"look"}'}).then(r=>r.json()).then(a=>{
		const i=a.save.inside,d=t=>Math.hypot(t.x+t.w/2-i.x,t.y+t.h/2-i.y),t=a.out.scene.things.filter(t=>t.kind==='` + kind + `').sort((a,b)=>d(a)-d(b))[0];
		const c=document.querySelector('.world'),r=c.getBoundingClientRect(),z=Math.max(2,Math.round(Math.min(r.width,r.height)/240));
		const at={clientX:r.left+r.width/2+(t.x+t.w/2-i.x)*z,clientY:r.top+r.height/2+(t.y+t.h/2-i.y)*z,bubbles:true,pointerId:1};c.setPointerCapture=()=>{};c.dispatchEvent(new PointerEvent('pointerdown',at))});1`)
}

// walkOut leaves the capital by its gate: with a key, with a tap beyond the map, and with a finger
// that is still down when the world is there, and goes back in.
func walkOut() {
	back := func() {
		wait(`document.querySelector('.over:not(.under) .world')&&/Enter Ox/.test(document.querySelector('.enter:not([hidden])')?.textContent)`)
		time.Sleep(700 * time.Millisecond)
	}
	in := func() {
		js(`document.querySelector('.enter').click()`)
		wait(`document.querySelector('.under .floorname')`)
		time.Sleep(time.Second)
		if js(`!!document.querySelector('.under .world')`) != "true" {
			fail("out of the town again at once")
		}
	}
	js(`dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowDown'}));1`)
	wait(`document.querySelector('.over:not(.under) .world')`)
	js(`dispatchEvent(new KeyboardEvent('keyup',{key:'ArrowDown'}));1`)
	back()
	in()
	// gate touches a spot so far below the gate.
	gate := func(kind string, below int) {
		js(`fetch('/api/adventure/dungeon',{method:'POST',headers:{'Content-Type':'application/json'},body:'{"do":"look"}'}).then(r=>r.json()).then(a=>{
			const i=a.save.inside,t=a.out.scene.things.filter(t=>t.out).sort((a,b)=>b.w-a.w)[0],c=document.querySelector('.world'),r=c.getBoundingClientRect(),z=Math.max(2,Math.round(Math.min(r.width,r.height)/240));
			const at={clientX:r.left+r.width/2+(t.x+t.w/2-i.x)*z,clientY:r.top+r.height/2+(t.y+t.h+` + fmt.Sprint(below) + `-i.y)*z,bubbles:true,pointerId:1,buttons:1};c.setPointerCapture=()=>{};c.dispatchEvent(new PointerEvent('` + kind + `',at))});1`)
	}
	gate("pointerdown", 25)
	back()
	in()
	gate("pointerdown", -60)
	time.Sleep(300 * time.Millisecond)
	gate("pointermove", 25)
	wait(`document.querySelector('.over:not(.under) .world')`)
	js(`(()=>{window.hash=()=>fetch('/api/adventure').then(r=>r.json()).then(a=>window.spot=a.save.x+','+a.save.y);window.hash()})();1`)
	time.Sleep(time.Second)
	was := js(`window.spot`)
	for i := range 10 { // the finger goes on over the map of the world
		js(fmt.Sprintf(`document.querySelector('.world').dispatchEvent(new PointerEvent('pointermove',{clientX:%d,clientY:60,bubbles:true,pointerId:1,buttons:1}));1`, 60+i))
		time.Sleep(200 * time.Millisecond)
	}
	js(`window.hash();1`)
	time.Sleep(500 * time.Millisecond)
	if now := js(`window.spot`); now != was {
		fail("the finger that walked out walks on, from %s to %s", was, now)
	}
	back()
	in()
}

// capital looks into the spell smith's, trades shards, and fights a round in the arena.
func capital() {
	click("Menu")
	at("/", `document.querySelector('.home')?.textContent.includes('Import from Forge')`)
	click("Import from Forge")
	wait(`document.querySelector('#save')`)
	bring(forgetest.Save("quick save", map[string]any{
		"name": "Robin", "adventure_mode": "Constructed", "heroRace": 7, "isFemale": false, "gold": 5000, "shards": 56, "life": 20, "maxLife": 20,
		"cards": []string{"4 Shock|FDN|[12]"}, "deckCount": 1, "selectedDeckIndex": 0, "deckName": "Burn", "deckCards": []string{"4 Shock|FDN|[12]", "40 Mountain|FDN|[280]"},
		"worldPosX": []float32{160}, "worldPosY": []float32{16 * 180},
	}, forgetest.World(200, forgetest.Place{Name: "Plains Capital", Label: "Ox", X: 160, Y: 16 * 180}, forgetest.Place{Name: "White Castle", Label: "White Castle", X: 100, Y: 16 * 170})))
	wait(`/5,000 gold/.test(document.querySelector('[role=status]').textContent)`)
	js(`window.confirm=()=>true`)
	click("Play on with this character")
	wait(`/Enter Ox/.test(document.querySelector('.enter')?.textContent)`)
	js(`document.querySelector('.enter').click()`)
	back := func() {
		js(`[...document.querySelectorAll('.bar button')].find(b=>/Back to/.test(b.textContent)).click()`)
		at("/adventure", `document.querySelector('.under .floorname')`)
		time.Sleep(700 * time.Millisecond)
	}
	wait(`document.querySelector('.under .floorname')`)
	time.Sleep(700 * time.Millisecond)
	shot("capital")
	walkOut()
	// A tap on the speech bubble in the door of the big building leads there, however far that is.
	tap("dialog")
	for i := 0; i < 15 && js(`!document.querySelector('.speech:not([hidden])')`) == "true"; i++ {
		time.Sleep(time.Second)
	}
	wait(`document.querySelector('.speech:not([hidden]) button')`)
	shot("capital-speech")
	js(`document.querySelector('.speech button').click()`)
	wait(`document.querySelector('.speech').hidden`)
	// The quest board: whatever it offers is accepted.
	tap("quest")
	for i := 0; i < 15 && js(`!document.querySelector('.speech:not([hidden])')`) == "true"; i++ {
		time.Sleep(time.Second)
	}
	wait(`document.querySelector('.speech:not([hidden]) button')`)
	shot("board")
	hear()
	if js(`document.querySelector('.tracker').hidden`) == "true" {
		fail("the board gave no quest")
	}
	shot("board-accepted")
	tap("shardtrader")
	at("/adventure/place/", `/Shard trader/.test(document.querySelector('.bar h1')?.textContent)`)
	click("Buy 5 shards for 100 gold")
	wait(`/4,900 gold · 61 shards/.test(document.querySelector('.bar').textContent)`)
	shot("trader")
	back()
	tap("spellsmith")
	at("/adventure/place/", `document.querySelector('.dye')`)
	js(`document.querySelectorAll('.dye')[4].click()`)
	wait(`document.querySelectorAll('.dye.on').length===1`)
	time.Sleep(300 * time.Millisecond)
	shot("smith")
	js(`[...document.querySelectorAll('button')].find(b=>/^Make one for .* gold/.test(b.textContent)).click()`)
	wait(`[...document.querySelectorAll('button')].some(b=>/^Take it for/.test(b.textContent))`)
	time.Sleep(time.Second)
	shot("smith-card")
	js(`[...document.querySelectorAll('button')].find(b=>/^Take it for/.test(b.textContent)).click()`)
	wait(`document.querySelector('.dye')`)
	back()
	tap("arena")
	at("/adventure/place/", `document.querySelector('.prizes')`)
	click("Enter for 100 gold")
	wait(`[...document.querySelectorAll('button')].some(b=>/^Fight /.test(b.textContent))`)
	shot("arena")
	js(`[...document.querySelectorAll('button')].find(b=>/^Fight /.test(b.textContent)).click()`)
	at("/game/", `document.querySelector('.prompt')`)
	duel("arena-duel")
	wait(`document.querySelector('dialog')&&/arena|next round/.test(document.querySelector('dialog').textContent)`)
	shot("arena-after")
	js(`document.querySelector('dialog .main').click()`)
	time.Sleep(500 * time.Millisecond)
	if js(`location.pathname`) != "/adventure" {
		js(`[...document.querySelectorAll('button')].find(b=>/^(Leave with|Give up)/.test(b.textContent)).click()`)
		wait(`[...document.querySelectorAll('.bar button')].some(b=>/Back to/.test(b.textContent))`)
		js(`document.querySelector('dialog')?.close()`)
		back()
	}
}

// inside brings a character over who stands before a dungeon, walks in, talks to somebody,
// fights, and comes out again.
func inside() {
	click("Menu")
	at("/", `document.querySelector('.home')?.textContent.includes('Import from Forge')`)
	click("Import from Forge")
	wait(`document.querySelector('#save')`)
	bring(forgetest.Save("quick save", map[string]any{
		"name": "Robin", "adventure_mode": "Constructed", "heroRace": 7, "isFemale": false, "gold": 1234, "shards": 56, "life": 20, "maxLife": 20,
		"cards": []string{"4 Shock|FDN|[12]"}, "deckCount": 1, "selectedDeckIndex": 0, "deckName": "Burn", "deckCards": []string{"4 Shock|FDN|[12]", "40 Mountain|FDN|[280]"},
		"worldPosX": []float32{160}, "worldPosY": []float32{16 * 180},
	}, forgetest.World(200, forgetest.Place{Name: "Fort2", Label: "Fort of Wizards", X: 160, Y: 16 * 180}, forgetest.Place{Name: "Castle", Label: "Fort", X: 230, Y: 16 * 182}, forgetest.Place{Name: "VampireCastle", Label: "Vampires", X: 300, Y: 16 * 182}, forgetest.Place{Name: "MageTowerW1", Label: "White Tower", X: 370, Y: 16 * 182}, forgetest.Place{Name: "Monastery", Label: "Monks", X: 230, Y: 16 * 176}, forgetest.Place{Name: "LavaForge1", Label: "Forge", X: 300, Y: 16 * 176}, forgetest.Place{Name: "Graveyard", Label: "Graves", X: 370, Y: 16 * 176}, forgetest.Place{Name: "Aerie", Label: "Aerie", X: 230, Y: 16 * 170}, forgetest.Place{Name: "FortBlue1", Label: "Blue Fort", X: 300, Y: 16 * 170}, forgetest.Place{Name: "SlimeCave", Label: "Slime", X: 370, Y: 16 * 170}, forgetest.Place{Name: "Cave", Label: "Cave", X: 160, Y: 16 * 170}, forgetest.Place{Name: "Plains Town", Label: "Ox", X: 460, Y: 16 * 178}, forgetest.Place{Name: "White Castle", Label: "White Castle", X: 100, Y: 16 * 170})))
	wait(`/1,234 gold/.test(document.querySelector('[role=status]').textContent)`)
	js(`window.confirm=()=>true`)
	click("Play on with this character")
	at("/adventure", `document.querySelector('.world')`)
	wait(`/Enter Fort of Wizards/.test(document.querySelector('.enter').textContent)`)
	time.Sleep(500 * time.Millisecond)
	shot("places")
	js(`document.querySelector('.enter').click()`)
	wait(`document.querySelector('.under .floorname')`)
	time.Sleep(time.Second)
	shot("dungeon")
	// Up the hall to whoever has something to say, as the pages would tell the server.
	js(`(async()=>{const p=b=>fetch('/api/adventure/dungeon',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(b)}).then(r=>r.json());
		const a=await p({do:'look'}),d=a.out.scene.things.find(t=>t.kind==='dialog');for(let i=0;i<8;i++){await new Promise(r=>setTimeout(r,1000));await p({do:'walk',x:234,y:d.y+d.h+4})}
		const b=await p({do:'touch',id:d.id,x:234,y:d.y+d.h+4});window.said=JSON.stringify(b)})();1`)
	wait(`window.said`)
	reload()
	wait(`document.querySelector('.speech:not([hidden]) button')`)
	time.Sleep(500 * time.Millisecond)
	shot("dungeon-speech")
	for range 8 {
		if js(`!!document.querySelector('.speech:not([hidden]) button')`) != "true" {
			break
		}
		js(`document.querySelector('.speech button').click()`)
		time.Sleep(500 * time.Millisecond)
	}
	js(`(()=>{const f=t=>dispatchEvent(new KeyboardEvent(t,{key:'ArrowUp'}));f('keydown');window.walking=setInterval(()=>f('keydown'),200);return 1})()`)
	wait(`document.querySelector('.speech:not([hidden])')||location.pathname.startsWith('/game/')`)
	js(`clearInterval(window.walking);dispatchEvent(new KeyboardEvent('keyup',{key:'ArrowUp'}));1`)
	time.Sleep(500 * time.Millisecond)
	shot("dungeon-talk")
	fmt.Println("met in the dungeon:", js(`document.querySelector('.speech')?.textContent||location.pathname`))
	// Whoever is talking gets the first answer; then the closest enemy is looked for.
	for range 8 {
		if js(`!!document.querySelector('.speech:not([hidden]) button')`) != "true" {
			break
		}
		js(`document.querySelector('.speech button').click()`)
		time.Sleep(500 * time.Millisecond)
	}
	js(`fetch('/api/adventure/dungeon',{method:'POST',headers:{'Content-Type':'application/json'},body:'{"do":"look"}'}).then(r=>r.json()).then(async a=>{const f=a.out?.scene?.things.find(t=>t.kind==='enemy'&&!t.still);const p=(u,b)=>fetch('/api/adventure/'+u,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(b)});if(f){await p('dungeon',{do:'touch',id:f.id});await p('duel',{thing:f.id})}window.set=1});1`)
	wait(`window.set||location.pathname.startsWith('/game/')`)
	reload()
	at("/game/", `document.querySelector('.prompt')`)
	duel("dungeon-duel")
	wait(`document.querySelector('.world')`)
	time.Sleep(time.Second)
	shot("dungeon-after")
	js(`document.querySelector('dialog')?.close()`)
	if js(`!!document.querySelector('.under')`) == "true" {
		click("Leave")
		wait(`document.querySelector('.world')&&!document.querySelector('.under')`)
	}
	shot("dungeon-left")
}

// bring picks a file on the page for a saved game of Forge.
func bring(file []byte) {
	js(fmt.Sprintf(`(()=>{const d=new DataTransfer();d.items.add(new File([Uint8Array.from(atob('%s'),c=>c.charCodeAt(0))],'1.sav'));const i=document.querySelector('#save');i.files=d.files;i.dispatchEvent(new Event('change'));return 1})()`, base64.StdEncoding.EncodeToString(file)))
}

// broughtOver replaces the adventure with a saved game of Forge, and turns to another of its decks.
func broughtOver() {
	click("Menu")
	at("/", `document.querySelector('.underway')?.lastElementChild.textContent.includes('Continue your adventure')`)
	shot("home-goes-on")
	click("Import from Forge")
	wait(`document.querySelector('#save')`)
	bring([]byte("not a save"))
	wait(`/not a saved game/.test(document.querySelector('[role=status]').textContent)`)
	bring(forgetest.Save("quick save", map[string]any{
		"name": "Robin", "adventure_mode": "Constructed", "heroRace": 7, "isFemale": false, "gold": 91234, "shards": 156, "life": 9, "maxLife": 12,
		"cards":     []string{"4 Shock|FDN|[12]", "2 Lightning Bolt|A25|[141]", "2 No Such Card|XXX|[1]"},
		"deckCount": 2, "selectedDeckIndex": 1, "deckName": "Burn", "deckCards": []string{"4 Shock|FDN|[12]", "2 No Such Card|XXX|[1]", "40 Mountain|FDN|[280]"},
		"deck_name_0": "Trees", "deck_0": []string{"50 Forest|FDN|[281]"},
		"inventory": []forgetest.Item{{ID: 5, Name: "Leather Boots", Slot: "Boots"}, {ID: 6, Name: "Garruk's Mighty Axe", Slot: "Left"}, {ID: 7, Name: "White Staff", Slot: "Ability1"}, {ID: 8, Name: "Steel Shield", Slot: "Right"}, {ID: 9, Name: "Manasight Amulet", Slot: "Neck"}}, "worldPosX": []float32{160}, "worldPosY": []float32{16 * 180},
	}, forgetest.World(200, forgetest.Place{Name: "Plains Town", Label: "Ox", X: 160, Y: 16 * 180}, forgetest.Place{Name: "Aerie", Label: "Nest", X: 260, Y: 16 * 178}, forgetest.Place{Name: "White Castle", Label: "White Castle", X: 100, Y: 16 * 176})))
	wait(`/91,234 gold/.test(document.querySelector('[role=status]').textContent)`)
	shot("bring")
	js(`window.confirm=()=>true`)
	click("Play on with this character")
	at("/adventure", `document.querySelector('.world')`)
	wait(`/Enter Ox/.test(document.querySelector('.enter').textContent)`)
	time.Sleep(500 * time.Millisecond)
	shot("bring-map")
	click("Deck")
	at("/adventure/deck", `document.querySelector('.decks h1')?.textContent==='Burn'`)
	js(`(()=>{const s=document.querySelector('select[aria-label="Deck in use"]');s.value=0;s.dispatchEvent(new Event('change'));return 1})()`)
	wait(`document.querySelector('.decks h1')?.textContent==='Trees'`)
	shot("bring-deck")
	// One's own cards are searched here, without the server.
	for q, want := range map[string]string{"c:r t:instant mv=1 ": "2", "t:elf ": "0"} {
		js(`(()=>{const s=document.querySelector('.decks input[type=search]');s.value=` + fmt.Sprintf("%q", q) + `;s.dispatchEvent(new Event('input'))})()`)
		wait(`document.querySelectorAll('.decks section:last-child .cards .nm').length===` + want)
	}
	if js(`performance.getEntriesByType('resource').filter(e=>/\/api\/cards$/.test(e.name)).length+' '+performance.getEntriesByType('resource').filter(e=>/\/api\/sources$/.test(e.name)).length`) != "0 1" {
		fail("the server searches among one's own cards")
	}
	// Typing fast makes one search, and a wheel turns until what it found is there.
	js(`(()=>{const post=Worker.prototype.postMessage;window.finds=0;Worker.prototype.postMessage=function(m){if(m.op==='find')window.finds++;return post.call(this,m)};
		const s=document.querySelector('.decks input[type=search]');for(const q of ['c','c:','c:r','c:r ','c:r t','c:r t:','c:r t:i','c:r t:instant']){s.value=q;s.dispatchEvent(new Event('input'))}window.wheel=!!document.querySelector('.seek.busy');return 1})()`)
	shot("search-busy")
	wait(`window.wheel&&window.finds===1&&!document.querySelector('.seek.busy')&&document.querySelectorAll('.decks section:last-child .cards .nm').length===2`)
	click("Close without saving")
	at("/adventure", `document.querySelector('.world')`)
	// Put everything on, heal with the staff, look into the town, and take it all to a duel.
	click("Items")
	at("/adventure/items", `document.querySelectorAll('.thing').length===5`)
	for i := range 5 {
		wait(fmt.Sprintf(`document.querySelectorAll('.thing.worn').length===%d`, i))
		js(`[...document.querySelectorAll('.thing:not(.worn) button')].find(b=>b.textContent==='Put on').click()`)
	}
	wait(`document.querySelectorAll('.thing.worn').length===5`)
	time.Sleep(500 * time.Millisecond)
	shot("items")
	click("Back")
	at("/adventure", `document.querySelector('.knacks button')`)
	js(`document.querySelector('.knacks button').click()`)
	wait(`/You gain 3 life/.test(document.querySelector('#toast')?.textContent)&&document.querySelector('.lifestat b').textContent==='12/12'`)
	shot("items-map")
	wait(`!document.querySelector('.enter').hidden`)
	js(`document.querySelector('.enter').click()`)
	wait(`document.querySelector('.under .floorname')`)
	time.Sleep(time.Second)
	shot("town")
	// A tap on the closest shop walks there and opens it.
	tap("shop")
	at("/adventure/place/", `document.querySelector('.sheet .bar h1')`)
	time.Sleep(500 * time.Millisecond)
	shot("shop")
	purchase()
	collection()
	reload()
	at("/adventure/place/", `document.querySelector('.sheet .bar .quiet')`)
	js(`[...document.querySelectorAll('.bar button')].find(b=>/Back to/.test(b.textContent)).click()`)
	at("/adventure", `document.querySelector('.under .floorname')`)
	time.Sleep(700 * time.Millisecond)
	at("/adventure", `document.querySelector('.under .floorname')`)
	click("Inn")
	at("/adventure/place/", `/Inn/.test(document.querySelector('.bar h1')?.textContent)`)
	shot("inn")
	contest()
	at("/adventure/place/", `document.querySelector('.contest')`)
	js(`[...document.querySelectorAll('.bar button')].find(b=>/Back to/.test(b.textContent)).click()`)
	at("/adventure", `document.querySelector('.under .floorname')`)
	click("Leave")
	wait(`document.querySelector('.world')&&!document.querySelector('.under')`)
	js(`(()=>{fetch('/api/adventure').then(r=>r.json()).then(a=>fetch('/api/adventure/duel',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({roam:a.save.roam[0].id,x:a.save.x,y:a.save.y})})).then(()=>1);return 1})()`)
	time.Sleep(time.Second)
	reload()
	at("/game/", `document.querySelector('.prompt')`)
	time.Sleep(3 * time.Second)
	shot("items-duel")
	duel("items-won")
	wait(`document.querySelector('.world')&&document.querySelector('dialog')`)
	shot("items-after")
	js(`document.querySelector('dialog')?.close()`)
}

// purchase buys the first thing in a shop that can be paid for. A tap only asks, and two in a row buy nothing.
func purchase() {
	wait(`document.querySelector('.shop .card:not(:disabled), .thing .main:not(:disabled)')`)
	purse := js(`document.querySelector('.bar span').textContent`)
	first := `document.querySelector('.shop .card:not(:disabled), .thing .main:not(:disabled)')`
	js(first + `.click()`)
	wait(`document.querySelector('dialog.offer')`)
	js(`[...document.querySelectorAll('dialog.offer button')].find(b=>b.textContent==='Buy').click()`)
	time.Sleep(700 * time.Millisecond)
	shot("shop-offer")
	if got := js(`document.querySelector('.bar span').textContent`); got != purse || js(`!!document.querySelector('dialog.offer')`) != "true" {
		fail("bought by tapping twice: %s, then %s", purse, got)
	}
	js(`[...document.querySelectorAll('dialog.offer button')].find(b=>b.textContent==='Cancel').click()`)
	wait(`!document.querySelector('dialog.offer')`)
	js(first + `.click()`)
	wait(`[...document.querySelectorAll('dialog.offer button')].some(b=>b.textContent==='Buy'&&!b.disabled)`)
	js(`(()=>{const b=[...document.querySelectorAll('dialog.offer button')].find(b=>b.textContent==='Buy');b.click();b.click()})()`)
	wait(fmt.Sprintf(`!document.querySelector('dialog.offer')&&/Bought/.test(document.querySelector('#toast').textContent)&&document.querySelector('.bar span').textContent!==%q`, purse))
	js(`document.querySelector('dialog')?.close()`)
}

// collection marks two cards, sells them in one go, and comes back to the shop.
func collection() {
	shop := js(`location.pathname`)
	click("Sell cards")
	at("/adventure/cards", `document.querySelector('.own li')`)
	time.Sleep(300 * time.Millisecond)
	shot("collection")
	js(`(()=>{const s=document.querySelector('.look input');s.value='lightning b';s.dispatchEvent(new Event('input'))})()`)
	wait(`document.querySelectorAll('.own li').length===1`)
	js(`document.querySelector('.own .step button:last-child').click()`)
	js(`document.querySelector('.own li>button').click()`)
	wait(`/^2 cards marked/.test(document.querySelector('.till b').textContent)&&document.querySelector('.own .step button:last-child').disabled`)
	reload() // what is marked stays so
	at("/adventure/cards", `/^2 cards marked/.test(document.querySelector('.till b')?.textContent)`)
	js(`(()=>{const s=document.querySelector('.look select');s.value='marked';s.dispatchEvent(new Event('change'))})()`)
	wait(`document.querySelectorAll('.own li').length===1`)
	shot("collection-marked")
	purse := js(`document.querySelector('.bar span').textContent`)
	js(`document.querySelector('.till .main').click()`)
	wait(`[...document.querySelectorAll('dialog button')].some(b=>b.textContent==='Sell'&&!b.disabled)`)
	shot("collection-sell")
	js(`[...document.querySelectorAll('dialog button')].find(b=>b.textContent==='Sell').click()`)
	wait(fmt.Sprintf(`!document.querySelector('dialog')&&/Sold 2 cards/.test(document.querySelector('#toast').textContent)&&document.querySelector('.bar span').textContent!==%q&&!document.querySelector('.own li')`, purse))
	click("Back")
	at(shop, `document.querySelector('.sheet .bar h1')`)
}

// contest enters the draft or sealed tournament at the inn, looks into a lobby for
// friends, and begins alone.
func contest() {
	inn := js(`location.pathname`)
	js(`[...document.querySelectorAll('.contest button')].find(b=>/Enter for .* shards/.test(b.textContent)).click()`)
	at("/adventure/event", `/Play with the computer/.test(document.body.innerText)`)
	shot("contest")
	click("Invite friends")
	at("/friend/", `document.querySelector('.seat')&&!document.querySelector('.starters').getClientRects().length&&document.querySelector('#of').disabled`)
	shot("contest-lobby")
	click("Close lobby")
	click("Close it")
	at("/", `document.querySelector('.home')`)
	js(`location.href='/adventure/quests'`)
	at("/adventure/quests", `/You have entered a/.test(document.body.innerText)`)
	click("Go to your event")
	at("/adventure/event", `/Play with the computer/.test(document.body.innerText)`)
	click("Play with the computer")
	// A sealed tournament, which it is on some days, begins with the deck.
	wait(`/^\/(pod|event)\//.test(location.pathname)&&document.querySelector('.card,.decks')`)
	time.Sleep(time.Second)
	shot("contest-begun")
	js(`location.href='/adventure/event'`)
	at("/adventure/event", `/It is going on/.test(document.body.innerText)`)
	shot("contest-on")
	js(`location.href=` + "'" + inn + "'")
}

// constructed brings a deck that needs fixing, and plays it.
func constructed() {
	click("Constructed Commander")
	at("/constructed", `document.querySelector('.past button')`)
	shot("brews")
	click("Import a deck")
	wait(`document.querySelector('#list')`)
	js(`document.querySelector('#list').value='https://www.moxfield.com/decks/abc'`)
	click("Import")
	wait(`/choose More/.test(document.querySelector('#toast.on')?.textContent)`)
	shot("import")
	faults-- // which the page has noted
	js(`document.querySelector('#list').value="1 Krenko, Mob Boss (DDT) 52\n1 Sol Ring (C21) 263 *F*\n2 Goblin Guide\n1 Counterspell\n1 No Such Card\n1 Impact Tremors\n30 Mountain (TRK) 319\n\nSIDEBOARD:\n1 Shock"`)
	click("Import")
	wait(`document.querySelectorAll('.faults li').length===4&&document.querySelectorAll('.decks section:last-child li').length>20`)
	shot("fix")
	if js(`(()=>{const [a,b]=[...document.querySelectorAll('.decks section')].map(x=>x.getBoundingClientRect()),l=document.querySelector('.decks section>.cards').getBoundingClientRect();return l.height>90&&(a.right<=b.left||l.bottom<=b.top)})()`) != "true" {
		fail("the deck's cards are out of sight or under something")
	}
	if got := js(`document.querySelector('.faults').innerText`); !strings.Contains(got, "No Such Card") || !strings.Contains(got, "colors: Counterspell") || !strings.Contains(got, "Too many of Goblin Guide") {
		fail("the deck's faults are said to be %s", got)
	}
	js(`(()=>{const s=document.querySelector('.decks input[type=search]');s.value='goblin chief';s.dispatchEvent(new Event('input'))})()`)
	wait(`document.querySelector('.decks section:last-child .cards .nm')?.textContent==='Goblin Chieftain'`)
	js(`document.querySelector('.decks section:last-child .cards button').click()`)
	seek := func(q string) {
		js(`(()=>{const s=document.querySelector('.decks input[type=search]');s.value=` + fmt.Sprintf("%q", q) + `;s.dispatchEvent(new Event('input'))})()`)
	}
	seek("t:goblin mv=1 usd<1")
	wait(`/prices/.test(document.querySelector('.decks section:last-child p.dear:not([hidden])')?.textContent)`)
	faults-- // likewise
	js(`document.querySelector('.syntax').open=true`)
	seek("t:goblin mv=1 pow>=2")
	wait(`!document.querySelector('.decks section:last-child p.dear:not([hidden])')&&[...document.querySelectorAll('.decks section:last-child .cards .nm')].some(x=>x.textContent==='Goblin Guide'||x.textContent==='Jackal Familiar'||x.textContent==='Goblin Cohort')`)
	js(`document.querySelector('.syntax').scrollIntoView()`)
	shot("syntax")
	js(`document.querySelector('.syntax').open=false`)
	seek("")
	click("Take out the extras")
	click("Take out")
	click("Dismiss")
	click("Fill up for me")
	wait(`document.querySelector('.faults .good')`)
	if n := js(`+document.querySelector('.decks .curve .lands').textContent.split(' ')[0]`); n != "37" {
		fail("the filled deck has %s lands", n)
	}
	shot("fixed")
	click("Save")
	wait(`document.querySelector('.brew select')`)
	shot("brew")
	if *phone && js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the deck's page is wider than the phone")
	}
	js(`(()=>{const f=document.querySelector('#foe');f.value=[...f.options].find(o=>/^Token Triumph/.test(o.text)).value;f.dispatchEvent(new Event('change'))})()`)
	click("Play")
	at("/game/", `document.querySelector('.prompt')`)
	duel("constructed")
	at("/constructed/", `/Games: (1 won, 0 lost|0 won, 1 lost)/.test(document.querySelector('.brew')?.textContent)`)
	wide()
	click("Back")
	at("/constructed", `document.querySelector('.past button')`)
	fmt.Println("played a constructed deck")
}

// sixty copies a tournament deck, looks at it in the editor, and plays it.
func sixty() {
	click("60-card constructed")
	at("/sixty", `document.querySelector('.past button')`)
	shot("sixty")
	js(`[...document.querySelectorAll('.past button')].find(b=>/^Dimir Midrange/.test(b.textContent)).click()`)
	at("/constructed/", `document.querySelector('.brew select')`)
	click("Back")
	at("/sixty", `[...document.querySelectorAll('.past')].length===2&&/^Dimir Midrange/.test(document.querySelector('.past button').textContent)`)
	click("Import a deck")
	wait(`document.querySelector('#list')`)
	js(`document.querySelector('#list').value="4 Goblin Guide\n5 Lightning Bolt\n40 Mountain\n\nSideboard\n4 Pyroblast"`)
	click("Import")
	wait(`document.querySelectorAll('.faults li').length===2&&document.querySelectorAll('.decks section:last-child li').length>20`)
	shot("sixty-fix")
	if got := js(`document.querySelector('.faults').innerText`); !strings.Contains(got, "Too many of Lightning Bolt") || !strings.Contains(got, "11 cards to add") {
		fail("the deck's faults are said to be %s", got)
	}
	click("Take out the extras")
	js(`(async()=>{for(let i=0;i<12;i++){[...document.querySelectorAll('.decks section:last-child .cards button')].find(b=>/Mountain/.test(b.textContent)).click();await new Promise(r=>setTimeout(r,30))}})()`)
	wait(`document.querySelector('.faults .good')`)
	click("Save")
	wait(`document.querySelector('.brew select')`)
	js(`(()=>{const f=document.querySelector('#foe');f.value=[...f.options].find(o=>/^Dimir Midrange/.test(o.text)).value;f.dispatchEvent(new Event('change'))})()`)
	shot("sixty-deck")
	if *phone && js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the deck's page is wider than the phone")
	}
	click("Play")
	at("/game/", `document.querySelector('.prompt')`)
	duel("sixty")
	at("/constructed/", `/Games: (1 won, 0 lost|0 won, 1 lost)/.test(document.querySelector('.brew')?.textContent)`)
	click("Back")
	at("/sixty", `document.querySelector('.past button')`)
	fmt.Println("played a deck of 60 cards")
}

// sky plays werewolves until night has fallen, and looks at how the page tells.
func sky() {
	click("60-card constructed")
	at("/sixty", `document.querySelector('.past button')`)
	click("Import a deck")
	wait(`document.querySelector('#list')`)
	js(`document.querySelector('#list').value="4 Tavern Ruffian\n4 Village Watch\n4 Harvesttide Infiltrator\n4 Spellrune Painter\n4 Fearful Villager\n4 Weaver of Blossoms\n24 Mountain\n12 Forest"`)
	click("Import")
	wait(`document.querySelector('.brew select')`)
	click("Play")
	at("/game/", `document.querySelector('.prompt')`)
	// A painting lies behind the board, and says whose it is.
	wait(`document.querySelector('.scene.on')`)
	time.Sleep(time.Second)
	shot("scene")
	js(`document.querySelector('.painter').click()`)
	wait(`/painted by/.test(document.querySelector('dialog[open]')?.textContent)&&/^https:/.test(document.querySelector('dialog[open] a').href)`)
	shot("scene-painter")
	click("Close")
	day := false
	for range 1500 {
		// by day, doing nothing makes it night
		if t := js(`document.querySelector('.table.day')&&!document.querySelector('dialog[open]')&&/^Your main/.test(document.querySelector('.prompt').textContent)?([...document.querySelectorAll('.ask .main')].at(-1)?.click(),'passed'):` + move); strings.HasPrefix(t, "OVER") {
			fail("the game was over before night fell")
		}
		if !day && js(`!!document.querySelector('.banner')&&/day/.test(document.querySelector('.banner').textContent)`) == "true" {
			day = true
			shot("sky-day-banner")
		}
		if js(`!!document.querySelector('.banner')&&/Night/.test(document.querySelector('.banner').textContent)`) == "true" {
			shot("sky-night-banner")
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	wait(`document.querySelector('.table.night .sky:not([hidden])')?.textContent.includes('Night')`)
	wait(`[...document.querySelectorAll('.log li')].some(x=>x.textContent==='It becomes day')&&[...document.querySelectorAll('.log li')].some(x=>/^It becomes night: .* no spells$/.test(x.textContent))`)
	time.Sleep(1200 * time.Millisecond)
	shot("sky-night")
	js(`document.querySelector('.sky').click()`)
	wait(`/two or more spells/.test(document.querySelector('#toast.on')?.textContent)`)
	shot("sky-why")
	fmt.Println("night fell")
}

// naming plays a card that names one until it asks, and names a card that is in neither deck.
func naming() {
	click("60-card constructed")
	at("/sixty", `document.querySelector('.past button')`)
	click("Import a deck")
	wait(`document.querySelector('#list')`)
	js(`document.querySelector('#list').value="4 Nevermore\n4 Pithing Needle\n4 Phyrexian Revoker\n4 Meddling Mage\n4 Runed Halo\n24 Plains\n16 Island"`)
	click("Import")
	wait(`document.querySelector('.brew select')`)
	click("Play")
	at("/game/", `document.querySelector('.prompt')`)
	asked := `document.querySelector('.buttons input[type=search]')`
	for i := range 1500 {
		if js(`!!`+asked) == "true" {
			break
		}
		if t := js(move); strings.HasPrefix(t, "OVER") || i == 1499 {
			fail("no card asked for a name")
		}
		time.Sleep(50 * time.Millisecond)
	}
	shot("naming")
	js(`(()=>{const b=` + asked + `;b.value='serra ang';b.dispatchEvent(new Event('input'))})()`)
	named := `[...document.querySelectorAll('.long button')].find(b=>b.textContent==='Serra Angel'||b.textContent==='Gilded Lotus')`
	js(`(()=>{const b=` + asked + `;if(/Needle|Revoker/.test(document.querySelector('.prompt').textContent)){b.value='gilded lot';b.dispatchEvent(new Event('input'))}})()`)
	wait(named)
	shot("named")
	js(named + `.click()`)
	wait(`[...document.querySelectorAll('.log li')].some(x=>/Tester names (Serra Angel|Gilded Lotus) for/.test(x.textContent))`)
	fmt.Println("named a card that nobody has")
}

// crowned plays a deck with many ways to become the monarch until somebody is.
func crowned() {
	click("60-card constructed")
	at("/sixty", `document.querySelector('.past button')`)
	click("Import a deck")
	wait(`document.querySelector('#list')`)
	js(`document.querySelector('#list').value="4 Palace Sentinels\n4 Palace Jailer\n4 Court of Grace\n4 Throne Warden\n4 Elite Vanguard\n40 Plains"`)
	click("Import")
	wait(`document.querySelector('.brew select')`)
	click("Play")
	at("/game/", `document.querySelector('.prompt')`)
	for range 1500 {
		if t := js(move); strings.HasPrefix(t, "OVER") {
			fail("the game was over without a monarch")
		}
		if js(`/monarch/.test(document.querySelector('.banner')?.textContent)`) == "true" {
			shot("crown-banner")
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	wait(`[...document.querySelectorAll('.log li')].some(x=>/becomes the monarch/.test(x.textContent))&&document.querySelectorAll('.player .crown:not([hidden])').length===1`)
	time.Sleep(1500 * time.Millisecond)
	shot("crown")
	fmt.Println("there is a monarch")
}

// wide looks at a table with more on it than fits.
func wide() {
	js(`window.unwiden=(()=>{const p=JSON.parse;JSON.parse=(...a)=>{const r=p(...a);const s=r?.view?.state;if(s&&!r.ai){const me=r.view.you,c=s.cards.find(c=>c.def&&c.own===me&&c.zone===6||c.def&&c.own===me);for(let i=0;i<24;i++){const id=s.cards.length;s.cards.push({...c,id,zone:3,ctl:me,tok:true,tap:i%3===0});s.field.push(id);r.view.now[id]={types:['Creature'],p:2,t:2,kw:[]}}}return r};return()=>{JSON.parse=p}})()`)
	click("Play")
	at("/game/", `document.querySelector('.row.wide.r')`)
	time.Sleep(time.Second)
	if *phone { // a finger drags it, from a card and from between two
		for _, from := range []string{`c.right-20`, `c.right+3`} {
			var x, y float64
			js(`document.querySelector('.row.wide').scrollLeft=0`)
			at := `(()=>{const l=[...document.querySelector('.row.wide').children].map(e=>e.getBoundingClientRect()),c=l.filter(c=>c.right<innerWidth-40).at(-1);return %s})()`
			fmt.Sscan(js(fmt.Sprintf(at, from)), &x)
			fmt.Sscan(js(fmt.Sprintf(at, `c.top+c.height/2`)), &y)
			touch(input.TouchStart, &input.TouchPoint{X: x, Y: y})
			for i := 1; i <= 10; i++ {
				touch(input.TouchMove, &input.TouchPoint{X: x - float64(i)*18, Y: y})
				time.Sleep(16 * time.Millisecond)
			}
			touch(input.TouchEnd)
			wait(`document.querySelector('.row.wide').scrollLeft>100`)
		}
		if js(`getComputedStyle(document.querySelector('.row.wide')).pointerEvents`) != "auto" {
			fail("Safari would not scroll this row")
		}
		time.Sleep(time.Second)
		// And by itself, where the browser does not scroll it.
		js(`(()=>{const r=document.querySelector('.row.wide'),c=r.children[3],f=(t,x)=>c.dispatchEvent(new PointerEvent(t,{pointerType:'touch',isPrimary:true,bubbles:true,clientX:x,clientY:450}));r.scrollLeft=0;f('pointerdown',300);f('pointermove',290);window.still=r.scrollLeft;f('pointermove',150);f('pointerup',150);window.moved=r.scrollLeft})()`)
		wait(`window.still===0&&window.moved===150`)
	}
	js(`document.querySelector('.row.wide').scrollLeft=200`)
	wait(`document.querySelector('.row.wide.l.r')`)
	shot("wide")
	js(`document.querySelector('.row.wide').scrollLeft=1e6`)
	wait(`document.querySelector('.row.wide.l:not(.r)')&&(()=>{const r=document.querySelector('.row.wide'),c=r.lastElementChild.getBoundingClientRect();return c.right<=innerWidth&&r.contains(document.elementFromPoint(c.left+c.width/2,c.top+c.height/2))})()`)
	js(`window.unwiden();history.back()`)
	at("/constructed/", `document.querySelector('.brew select')`)
	fmt.Println("scrolled a wide table")
}

// wording checks what the log says of cards that move, and what it keeps quiet.
func wording() {
	got := js(`(async()=>{const c=await import('/js/cards.js'),{lines}=await import('/js/log.js');
		const names=['Forest','Swamp','Shock','Opt'];await c.fetchFaces(names);
		const v={you:0,state:{players:[{name:'Ann'},{name:'Bob'}],cards:[...names.map(def=>({def})),{def:''}]}};
		let seq=0;const e=(m,p,i,from,to,x)=>({m,p,seq:++seq,from,to,...(i==null?{}:{c:{k:'c',i}}),...x}),z=(...a)=>e('ChangesZone',...a);
		const say=(...l)=>lines(l,v).map(x=>x.text).join('; ');
		return [
			say(z(1,0,1,4,{text:'mill'}),z(1,1,1,4,{text:'mill'}),z(1,2,1,4,{text:'mill'})),
			say(z(1,2,1,4),e('Surveil',1,null,0,0,{n:1})), say(e('Surveil',1,null,0,0,{n:2})),
			say(z(0,4,1,1),e('Scry',0,null,0,0,{n:2})),
			say(z(1,3,1,2),e('Drawn',1,3),z(1,2,1,2),e('Drawn',1,2)), say(z(0,3,1,2),e('Drawn',0,3)),
			say(z(1,2,2,4,{text:'discard'}),e('Discarded',1,2)), say(z(1,3,1,2),e('Shuffled',1)),
			say(z(1,0,1,3),e('Shuffled',1)), say(z(0,2,4,2)), say(z(0,2,4,5),z(0,3,4,5)), say(z(1,4,1,5)),
			say(z(0,2,3,4),e('Sacrificed',0,2)), say(z(0,2,3,4)), say(z(1,2,4,1),z(1,3,1,4,{text:'mill'}),z(1,3,4,1)),
		].join('\n')})()`)
	want := `Bob mills Forest, Swamp and Shock
Bob surveils 1, putting Shock into the graveyard
Bob surveils 2
Ann scries 2, putting 1 on the bottom
Bob draws 2 cards
Ann draws Opt
Bob discards Shock
a card goes from Bob’s library to hand; Bob shuffles
Forest goes from Bob’s library to the battlefield; Bob shuffles
Shock goes from Ann’s graveyard to hand
Shock and Opt go from Ann’s graveyard to exile
a card goes from Bob’s library to exile
Ann sacrifices Shock
Shock goes to the graveyard
a card goes from Bob’s graveyard to the library; Bob mills a card; a card goes from Bob’s graveyard to the library`
	if got != want {
		fail("the log says:\n%s", got)
	}
	fmt.Println("the log reads well")
}

// looks makes a picture of oneself.
func looks() {
	seen := func(where string) {
		wait(`(()=>{const i=document.querySelector('` + where + `');return i?.naturalWidth===128&&i.dataset.look.startsWith('dragon-ff00aa-')})()`)
	}
	js(`document.querySelector('.hello').click()`)
	at("/account", `[...document.querySelectorAll('.creature img')].filter(i=>i.naturalWidth===128).length===20`)
	js(`document.querySelector('.creature[title=Dragon]').click()`)
	js(`(()=>{const i=document.querySelector('#ink0');i.value='#ff00aa';i.dispatchEvent(new Event('input'))})()`)
	seen(".portrait > img")
	js(`(()=>{const s=document.querySelector('#speed');s.value='slow';s.dispatchEvent(new Event('change'))})()`)
	shot("account")
	if js(`[...document.querySelectorAll('.account *')].some(e=>e.getBoundingClientRect().right>innerWidth)`) == "true" {
		fail("the account page is too wide")
	}
	click("Save")
	wait(`document.querySelector('#toast.on')&&document.querySelector('.account .main').disabled`)
	if js(`(async()=>(await(await fetch('/api/me')).json()).speed)()`) != "slow" {
		fail("the speed is not saved")
	}
	js(`document.querySelector('#speed').scrollIntoView({block:'center'})`)
	shot("account-speed")
	click("Back")
	at("/", `document.querySelector('.home')`)
	seen(".hello img")
	shot("home-avatar")
}

// friendly meets somebody in a lobby, twice: in its own, and by their link.
func friendly(post func(path, body string) string) {
	seat := func(n int, has string) {
		wait(fmt.Sprintf(`document.querySelectorAll('.seat')[%d]?.innerText.includes(%q)`, n, has))
	}
	click("Play a game with friends")
	at("/friend/", `document.querySelector('#link')`)
	if js(`document.querySelector('#link').value===location.href`) != "true" {
		fail("the link is not the address")
	}
	seat(1, "Empty seat")
	shot("lobby-alone")
	code := strings.TrimPrefix(js(`location.pathname`), "/friend/")
	lobby := "/api/lobby/" + code
	post(lobby+"/enter", `{}`)
	seat(1, "Absent")
	post(lobby, `{"kind":"regular"}`)
	wait(`document.querySelector('input[value=regular]').checked&&[...document.querySelector('#deck').options].some(o=>o.value==='Red')`)
	js(`document.querySelector('input[value=commander]').click()`)
	wait(`[...document.querySelector('#deck').options].some(o=>o.value==='precon:Draconic Destruction')`)
	js(`(()=>{const d=document.querySelector('#deck');d.value='precon:Draconic Destruction';d.dispatchEvent(new Event('change'))})()`)
	post(lobby, `{"long":true}`)
	wait(`document.querySelector('#long').checked`)
	js(`document.querySelector('#long').click()`)
	time.Sleep(300 * time.Millisecond)
	wait(`!document.querySelector('#long').checked`)
	js(`document.querySelector('#long').click()`)
	wait(`document.querySelector('#long').checked`)
	time.Sleep(300 * time.Millisecond)
	click("I’m ready")
	seat(0, "Waiting for the others")
	wait(`[...document.querySelectorAll('.seat img')].every(i=>i.naturalWidth===128)`)
	shot("lobby")
	if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the lobby is too wide")
	}
	click("Not ready after all")
	seat(0, "Choose a deck")

	// The friend closes it by mistake, and its link opens it again.
	post(lobby, `{"close":true}`)
	wait(`/Absent closed “/.test(document.body.innerText)&&[...document.querySelectorAll('button')].some(b=>b.textContent==='Reopen it')`)
	shot("lobby-closed")
	click("Back")
	wait(`document.querySelector('.home')`)
	if js(`/Closed lobbies|Reopen/.test(document.body.innerText)`) == "true" {
		fail("the start page lists a closed lobby")
	}
	js(`location.href='/friend/` + code + `'`)
	wait(`[...document.querySelectorAll('button')].some(b=>b.textContent==='Reopen it')`)
	click("Reopen it")
	at("/friend/"+code, `document.querySelector('#link')`)
	seat(0, "Choose a deck")
	seat(1, "Absent")
	js(`(()=>{const d=document.querySelector('#deck');d.value='precon:Draconic Destruction';d.dispatchEvent(new Event('change'))})()`)

	post(lobby, `{"ready":{"deck":"precon:Token Triumph"}}`)
	seat(1, "Ready")
	click("Start with 2 players")
	at("/game/", `document.querySelectorAll('.zone .card').length===2&&[...document.querySelectorAll('.life')].every(x=>x.textContent==='40')`)
	wait(`document.querySelector('.player.me img').dataset.look.startsWith('dragon-ff00aa')&&document.querySelector('.player.me img').naturalWidth===128`)
	shot("friend-game")
	steady()
	if js(`!!document.querySelector('.ask .main')`) == "true" { // this one decides first
		js(`document.querySelector('.ask .main').click()`)
	}
	wait(`/Absent is away. The game is saved/.test(document.querySelector('.prompt').textContent)`)
	shot("long")
	if *phone { // the menu has it too, away from giving up
		js(`document.querySelector('.more').click()`)
		wait(`[...document.querySelectorAll('.menu-duel .bar button')].some(b=>b.textContent==='Leave for now')&&!document.querySelector('.menu-duel .opts .leave').offsetParent`)
		time.Sleep(300 * time.Millisecond)
		shot("long-menu")
		js(`document.querySelector('.menu-duel .bar .leave').click()`)
	} else {
		wait(`document.querySelector('aside .opts .leave').offsetParent`)
		js(`document.querySelector('.ask .buttons .leave').click()`)
	}
	at("/friend/", `document.querySelector('.lobby .buttons:not([hidden]) button.main')&&/still going/.test(document.body.innerText)`)
	shot("lobby-playing")
	click("Leave or close")
	wait(`document.querySelector('dialog .quit')`)
	js(`[...document.querySelectorAll('dialog button')].find(b=>b.textContent==='Leave').click()`)
	wait(`document.querySelector('.home')`)

	// Somebody without a name comes by a link, and another finds the lobby full.
	post(lobby+"/leave", `{}`)
	var l struct{ Code string }
	json.Unmarshal([]byte(post("/api/lobby", `{"kind":"regular"}`)), &l)
	js(`(async()=>{const u=await import('/js/util.js');await u.api('signout',{});location.href='/friend/` + l.Code + `'})()`)
	wait(`location.pathname==='/friend/` + l.Code + `'&&document.querySelector('#name')&&/You are invited to /.test(document.body.innerText)`)
	shot("invited")
	js(`document.querySelector('#name').value='Tester'`)
	click("Begin")
	seat(1, "Absent")
	next := func(name string) {
		js(`(async()=>{const u=await import('/js/util.js');await u.api('signout',{});await u.api('session',{name:'` + name + `'});location.reload()})()`)
	}
	for _, n := range []string{"Third", "Fourth"} {
		next(n)
		seat(0, n+" (you)")
	}
	shot("four")
	next("Fifth")
	wait(`/lobby is full/.test(document.body.innerText)`)
	shot("full")
	click("Open your own lobby")
	seat(1, "Empty seat")
	// Going back keeps it open, and closing it is asked about.
	click("Back")
	wait(`[...document.querySelectorAll('.underway button')].some(b=>/nobody else is here yet/.test(b.textContent))`)
	shot("lobby-open")
	js(`[...document.querySelectorAll('.underway button')].find(b=>/nobody else is here yet/.test(b.textContent)).click()`)
	seat(1, "Empty seat")
	shot("lobby-own")
	click("Close lobby")
	wait(`document.querySelector('dialog .quit')`)
	shot("lobby-close")
	click("Close it")
	wait(`document.querySelector('.home')&&!/nobody else is here yet/.test(document.body.innerText)&&!/Closed lobbies/.test(document.body.innerText)`)
	// A page that is older than the server loads itself anew once it is back at the start, but not twice in a row.
	js(`(()=>{window.old=true;const f=window.fetch;window.fetch=async(...a)=>{const r=await f(...a);return new Response(await r.text(),{status:r.status,headers:{'X-Version':'newer'}})}})()`)
	click("Play a game with friends")
	seat(1, "Empty seat")
	click("Back")
	wait(`!window.old&&document.querySelector('.home')`)
	js(`(()=>{const d=[...document.querySelectorAll('.underway .kept')].find(b=>/nobody else is here yet/.test(b.textContent));d.querySelector('.end').click()})()`)
	click("Close it")
	wait(`document.querySelector('.home')&&!/nobody else is here yet/.test(document.body.innerText)`)
	post("/api/lobby/"+l.Code+"/leave", `{}`)
	fmt.Println("met a friend in a lobby")
}

// people starts a game with somebody who never connects, and looks at some cards.
func people(addr string) {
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
	post("/api/session", `{"name":"Absent"}`)
	looks()
	friendly(post)
	var l struct{ Code string }
	json.Unmarshal([]byte(post("/api/lobby", `{"kind":"regular"}`)), &l)
	post("/api/lobby/"+l.Code, `{"ready":{"deck":"Red"}}`)
	js(`(async()=>{const u=await import('/js/util.js'),d=await import('/js/duel.js');const at='lobby/` + l.Code + `',m=await u.api('me');await u.api('account',{name:m.name,avatar:m.avatar,speed:'slow'});await u.api(at+'/enter',{});const g=await u.api(at,{ready:{deck:'Blue'}});d.duel(document.querySelector('#app'),g.game,{onLeave(){}})})()`)
	wait(`document.querySelector('.prompt')?.textContent`)
	if js(`!!document.querySelector('.ask .main')`) == "true" { // this one decides first
		js(`document.querySelector('.ask .main').click()`)
	}
	wait(`/not connected. You can claim the win in 10 minutes/.test(document.querySelector('.prompt').textContent)`)
	if js(`document.querySelector('.table').style.getPropertyValue('--tempo')`) != "2" {
		fail("the game is not slow")
	}
	shot("absent")
	order()
	for i, n := range []string{"Serra Angel", "Delver of Secrets", "Fuss", "Invasion of Zendikar", "Cut", "Bonecrusher Giant"} {
		js(`(async()=>{const c=await import('/js/cards.js'),u=await import('/js/util.js');await c.fetchFaces(["` + n + `"]);window.test?.close();window.test=u.dialog(c.cardButton("` + n + `",{},"R"))})()`)
		wait(`document.querySelector('dialog .card b')?.textContent==="` + n + `"`)
		js(`document.querySelector('dialog .card').dispatchEvent(new PointerEvent('pointerenter',{pointerType:'mouse'}))`)
		wait(`document.querySelector('#preview .photo img')?.complete`)
		shot(fmt.Sprint("card-", i))
	}
	js(`window.test.close()`)
	wording()
}

// order looks at a question that takes much setting up in a game: which of several
// abilities goes first.
func order() {
	js(`(()=>{const s=sockets.findLast(s=>s.readyState===1&&s.url.includes('/game/'));
		s.addEventListener('message',e=>{const m=JSON.parse(e.data);if(m.t!=='view'||window.sent)return;window.sent=[];s.send=x=>window.sent.push(JSON.parse(x));
			const again=()=>{m.view.decision={seq:9999,player:m.view.you,kind:'choose',why:'order',prompt:'Which of your abilities should resolve first?',min:3,max:3,options:[
				{label:'Impact Tremors: Whenever a creature you control enters, Impact Tremors deals 1 damage to each opponent. (2 times)'},{label:'Whenever another creature enters, Soul Warden gives you 1 life.'},{label:'Elemental Bond: Whenever a creature you control with power 3 or greater enters, draw a card.'}]};
				s.onmessage({data:JSON.stringify(m)})};setTimeout(again,300)});
		s.send(JSON.stringify({t:'full',seat:+(document.querySelector('.player.me')?.dataset.p||0),on:false}));s.send(JSON.stringify({t:'full',seat:1,on:false}))})()`)
	wait(`/resolve first/.test(document.querySelector('.prompt').textContent)&&document.querySelectorAll('.rank').length===3`)
	shot("order")
	if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the abilities are too wide")
	}
	click("Elemental Bond")
	wait(`/^1. Elemental/.test(document.querySelector('.rank.main').textContent)`)
	click("Soul Warden") // the last goes by itself
	wait(`window.sent.some(m=>m.t==='answer')`)
	if got := js(`JSON.stringify(window.sent.find(m=>m.t==='answer').answer.picks)`); got != "[2,1,0]" {
		fail("the order is %s", got)
	}
	js(`sockets.forEach(s=>delete s.send)`)
}

// tournament drafts with others, who are played by the computer, and plays until it is over.
func tournament(addr string) {
	click("Draft with friends")
	at("/friend/", `document.querySelector('#link')`)
	wait(`document.querySelector('#of').offsetParent&&document.querySelectorAll('.seat').length===2`)
	of := `[...document.querySelector('#of').options].find(o=>o.parentElement.label==='Sets').value`
	if *cube {
		of = `document.querySelector('#of').options[0].value`
	}
	js(`(()=>{const d=document.querySelector('#of');d.value=` + of + `;d.dispatchEvent(new Event('change'))})()`)
	time.Sleep(500 * time.Millisecond)
	code := strings.TrimPrefix(js(`location.pathname`), "/friend/")
	if *others > 0 {
		crowd := exec.Command("bin/soak", "-url", "http://"+addr, "-join", code, "-think", strings.TrimSuffix(strings.Repeat("20ms,", *others), ","), "-for", "30m")
		crowd.Stdout, crowd.Stderr = os.Stderr, os.Stderr
		if err := crowd.Start(); err != nil {
			fail("%v", err)
		}
		stops = append(stops, func() { crowd.Process.Kill() })
	}
	wait(fmt.Sprintf(`document.querySelectorAll('.seat.sure').length===%d`, *others))
	shot("pod-lobby")
	click("Start with")
	at("/pod/", `document.querySelector('.pack .card')`)
	for n := 0; ; n++ {
		if n > 80 {
			fail("the draft does not end")
		}
		if js(`location.pathname.startsWith('/event/')`) == "true" {
			break
		}
		wait(`location.pathname.startsWith('/event/')||document.querySelector('.pack .card')&&!document.querySelector('.took')`)
		if js(`location.pathname.startsWith('/event/')`) == "true" {
			break
		}
		if n == 0 && !strings.Contains(js(`document.querySelector('.table-status').textContent`), ":") {
			fail("there is no clock")
		}
		was := js(`document.querySelector('.bar p').textContent.split('·')[0]`)
		js(`[...document.querySelectorAll('.pack .card')].slice(0,` + map[bool]string{true: "2", false: "1"}[*cube] + `).forEach(c=>c.click())`)
		if n == 3 {
			shot("pod-draft")
		}
		js(`document.querySelector('.draft .main').click()`)
		if n == 3 {
			time.Sleep(30 * time.Millisecond)
			shot("pod-took")
		}
		wait(`location.pathname.startsWith('/event/')||document.querySelector('.bar p')?.textContent.split('·')[0]!==` + fmt.Sprintf("%q", was))
	}
	fmt.Println("drafted")
	click("Play this deck")
	at("/pod/", `document.querySelector('.next')&&document.querySelectorAll('.standings tbody tr').length===8`)
	time.Sleep(time.Second)
	shot("pod-round")
	if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the tournament is too wide")
	}
	rounds := 0
	for games := 0; games < 12; {
		time.Sleep(300 * time.Millisecond)
		if js(`!!document.querySelector('.phases')`) == "true" {
			games++
			duel(fmt.Sprintf("pod-game-%d", games))
			wait(`/^.(pod|deck)./.test(location.pathname)&&document.querySelector('.next')`) // the results come at once if it was the last
			shot(fmt.Sprintf("pod-after-%d", games))
			continue
		}
		s := js(`document.querySelector('.next h2')?.textContent||''`)
		if strings.Contains(s, "won the draft") {
			fmt.Println(s, js(`document.querySelector('.standings').innerText`))
			at("/deck/", `document.querySelector('.matches')&&document.querySelectorAll('.standings tbody tr').length===8&&document.querySelectorAll('.pairs li').length===12`)
			time.Sleep(500 * time.Millisecond)
			shot("pod-over")
			if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
				fail("the results are too wide")
			}
			js(`location.href='/'`)
			at("/", `document.querySelector('.menu')`)
			if js(`/See the results/.test(document.body.innerText)`) == "true" {
				fail("the results were seen, but are still announced")
			}
			click("Past drafts")
			at("/decks", `document.querySelector('.past .company .you')`)
			fmt.Println(js(`document.querySelector('.past .company').innerText.replaceAll('\n',' ')`))
			// With one against the computer, too, there are two kinds to choose from.
			js(`(async()=>{const p=(u,b)=>fetch('/api/'+u,b&&{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(b)}).then(r=>r.json());
				const c=(await p('sets'))[0].code,e=await p('events',{kind:'sealed',sets:Array(6).fill(c)}),x=await p('event/'+e.id);
				await p('event/'+e.id+'/deck',{deck:x.deck});window.made=1})()`)
			wait(`window.made`)
			reload()
			at("/decks", `document.querySelectorAll('.past li').length===2&&document.querySelectorAll('.past .mark.solo').length===1`)
			shot("past-both")
			js(`document.querySelectorAll('.kinds button')[2].click()`)
			wait(`document.querySelectorAll('.past li').length===1&&!document.querySelector('.past .mark.solo')`)
			js(`document.querySelectorAll('.kinds button')[1].click()`)
			wait(`document.querySelectorAll('.past li').length===1&&document.querySelector('.past .mark.solo')`)
			js(`location.href='/'`)
			at("/", `document.querySelector('.underway .mark.solo')`)
			shot("home-solo")
			return
		}
		if n := int(roundOf(s)); n > rounds {
			rounds = n
			fmt.Println(s)
		}
		js(`[...document.querySelectorAll('.next .main')].find(b=>!b.disabled)?.click()`)
	}
	fail("the tournament does not end")
}

// roundOf is the number of the round in a heading.
func roundOf(s string) (n int64) {
	fmt.Sscanf(s, "Round %d", &n)
	return
}

// company starts a Commander game against n others, whom a program plays.
func company(addr string, n int) {
	click("Play a game with friends")
	at("/friend/", `document.querySelector('#link')`)
	js(`document.querySelector('input[value=commander]').checked||document.querySelector('input[value=commander]').click()`)
	wait(`[...document.querySelector('#deck').options].some(o=>o.value==='precon:Draconic Destruction')`)
	js(`(()=>{const d=document.querySelector('#deck');d.value='precon:Draconic Destruction';d.dispatchEvent(new Event('change'))})()`)
	code := strings.TrimPrefix(js(`location.pathname`), "/friend/")
	crowd := exec.Command("bin/soak", "-url", "http://"+addr, "-join", code, "-deck", "precon:Token Triumph", "-think", strings.TrimSuffix(strings.Repeat("300ms,", n), ","), "-for", "20m")
	crowd.Stdout, crowd.Stderr = os.Stderr, os.Stderr
	if err := crowd.Start(); err != nil {
		fail("%v", err)
	}
	stops = append(stops, func() { crowd.Process.Kill() })
	wait(fmt.Sprintf(`document.querySelectorAll('.seat.sure').length===%d`, n))
	shot("lobby-four")
	click(fmt.Sprintf("Start with %d players", n+1))
	at("/game/", `document.querySelectorAll('.chip').length===`+fmt.Sprint(n)+`&&document.querySelectorAll('.foe').length===`+fmt.Sprint(n))
	time.Sleep(time.Second)
}

// table plays Commander with two or three others, who are played by the computer.
func table(addr string) {
	company(addr, *others)
	shot("table")
	front := func() string {
		return js(`document.querySelector('.chip[aria-pressed=true] > span:last-child').textContent`)
	}
	still := `!document.querySelector('.turning')`
	if js(`(()=>{const b=document.querySelector('.foe:not([style*=hidden])');b.id='b0';return true})()`) != "true" {
		fail("nobody is in front")
	}
	// Dragging the opponent's row turns to the next, following the finger.
	var x, y, w float64
	fmt.Sscan(js(`(()=>{const r=document.querySelector('#b0 .edge').getBoundingClientRect();return [r.left+r.width*.7,r.top+r.height/2,r.width].join(' ')})()`), &x, &y, &w)
	was := front()
	down, over, up := func() {}, func(float64) {}, func() {}
	if *phone {
		down = func() { touch(input.TouchStart, &input.TouchPoint{X: x, Y: y}) }
		over = func(d float64) { touch(input.TouchMove, &input.TouchPoint{X: x + d, Y: y}) }
		up = func() { touch(input.TouchEnd) }
	} else {
		mouse := func(t input.MouseType, d float64) {
			if err := chromedp.Run(ctx, input.DispatchMouseEvent(t, x+d, y).WithButton(input.Left).WithClickCount(1)); err != nil {
				fail("%v", err)
			}
		}
		far := 0.0
		down = func() { mouse(input.MousePressed, 0) }
		over = func(d float64) { far = d; mouse(input.MouseMoved, d) }
		up = func() { mouse(input.MouseReleased, far) }
	}
	drag := func(share float64, name string) {
		down()
		for i := 1; i <= 12; i++ {
			over(w * share * float64(i) / 12)
			time.Sleep(20 * time.Millisecond)
		}
		if js(still) == "true" {
			shot("stuck")
			fail("the table does not turn")
		}
		shot(name)
		time.Sleep(150 * time.Millisecond) // it rests before it is let go
		up()
		wait(still)
	}
	drag(-0.55, "turning")
	if front() == was {
		fail("dragging does not turn to another opponent")
	}
	drag(0.55, "turning-back")
	if n := front(); n != was {
		fail("turning back shows %s instead of %s", n, was)
	}
	drag(-0.2, "turning-little")
	if n := front(); n != was {
		fail("a small drag turns to %s", n)
	}
	js(`document.querySelector('.chip[aria-pressed=false]').click()`)
	time.Sleep(100 * time.Millisecond)
	wait(still)
	if front() == was {
		fail("a click on a name does not turn there")
	}
	fmt.Println("looked around")
	duel("table")
}

var srv *exec.Cmd

// serve starts the server, and waits until it answers.
func serve(addr, where string) {
	srv = exec.Command("bin/mtgweb", "-addr", addr, "-db", where, "-web", "web")
	srv.Stdout, srv.Stderr = os.Stderr, os.Stderr
	srv.Env = append(os.Environ(), "ADMIN_EMAIL=admin@example.com")
	if err := srv.Start(); err != nil {
		fail("%v", err)
	}
	for i := 0; i < 100; i++ {
		time.Sleep(100 * time.Millisecond)
		if r, err := http.Get("http://" + addr + "/healthz"); err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return
			}
		}
	}
	fail("the server did not start")
}

func main() {
	flag.Parse()
	os.MkdirAll(*out, 0o755)
	const addr = "localhost:8097"
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
		fail("something is already listening on %s", addr)
	}
	tmp, err := os.MkdirTemp("", "mtgweb-e2e")
	if err != nil {
		fail("%v", err)
	}
	stops = append(stops, func() { os.RemoveAll(tmp) })
	where := *db
	if where == "" {
		where = filepath.Join(tmp, "e2e.db")
	}
	serve(addr, where)
	stops = append(stops, func() { srv.Process.Kill(); srv.Wait() }) // or the next run finds it still listening

	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.WindowSize(1400, 1000), chromedp.WSURLReadTimeout(90*time.Second)) // a cold start can be slow, and touches outside the window do not scroll
	if *chrome != "" {
		opts = append(opts, chromedp.ExecPath(*chrome))
	}
	if os.Getenv("CI") != "" { // a machine for this only, which has no sandbox for it, and the page is our own
		opts = append(opts, chromedp.NoSandbox)
	}
	a, stop := chromedp.NewExecAllocator(context.Background(), opts...)
	stops = append(stops, stop)
	ctx, stop = chromedp.NewContext(a, chromedp.WithErrorf(func(string, ...any) {}))
	stops = append(stops, stop)
	chromedp.ListenTarget(ctx, func(e any) {
		switch e := e.(type) {
		case *runtime.EventConsoleAPICalled:
			if e.Type == "error" {
				faults++
				for _, x := range e.Args {
					fmt.Println("ERROR", string(x.Value), x.Description)
				}
			}
		case *runtime.EventExceptionThrown:
			faults++
			fmt.Println("ERROR", e.ExceptionDetails.Error())
		}
	})
	wide, high := int64(1360), int64(820)
	if *phone {
		wide, high = 390, 844
	}
	if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(wide, high, 1, *phone), emulation.SetTouchEmulationEnabled(*phone), chromedp.ActionFunc(func(c context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(`window.sockets=[];window.WebSocket=class extends WebSocket{constructor(...a){super(...a);sockets.push(this)}}`).Do(c)
		return err
	}), chromedp.Navigate("http://"+addr+"/")); err != nil {
		fail("%v", err)
	}
	wait(`document.querySelector('#name')`)
	shot("welcome")
	js(`document.querySelector('#name').value='Tester'`)
	click("Begin")
	wait(`document.querySelector('.menu')`)
	shot("home")
	switch flag.Arg(0) {
	case "adventure":
		adventure(where)
	case "crown":
		crowned()
	case "name":
		naming()
	case "world":
		world(addr, where)
	case "floors":
		floors()
	case "admin":
		admin(where)
	case "commander":
		commander()
	case "constructed":
		constructed()
	case "sixty":
		sixty()
	case "sky":
		sky()
	case "people":
		people(addr)
	case "watch":
		watch(addr)
	case "pair":
		pair(addr)
	case "pod":
		tournament(addr)
	case "long":
		longplay(addr)
	case "table":
		table(addr)
	case "combat":
		combat(addr, where)
	default:
		limited()
	}
	fmt.Println("screenshots are in", *out)
	if faults > 0 {
		fail("%d errors on the page", faults)
	}
	leave(0)
}

// admin looks at who plays and what, which is refused until the player is the admin.
// becomeAdmin signs the player in with the admin's address. That needs Google, so the database is told instead.
func becomeAdmin(where string) {
	id := js(`fetch('/api/me').then(r=>r.json()).then(m=>m.id)`)
	sql := `PRAGMA busy_timeout = 5000; INSERT INTO identities (issuer, subject, player, email) VALUES ('google', '1', '` + id + `', 'admin@example.com');`
	if b, err := exec.Command("sqlite3", where, sql).CombinedOutput(); err != nil {
		fail("%v: %s", err, b)
	}
}

func admin(where string) {
	at := func(path string) {
		if err := chromedp.Run(ctx, chromedp.Evaluate(fmt.Sprintf(`history.pushState({n:1},'',%q);dispatchEvent(new PopStateEvent('popstate'))`, path), nil)); err != nil {
			fail("%v", err)
		}
	}
	faulty := faults
	at("/admin")
	wait(`document.querySelector('#toast.on') && location.pathname === '/'`)
	time.Sleep(200 * time.Millisecond)
	faults = faulty // being refused is what should happen

	id := js(`fetch('/api/me').then(r=>r.json()).then(m=>m.id)`)
	js(`fetch('/api/events',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({kind:'sealed',sets:Array(6).fill('FRA')})}).then(r=>r.status)`)
	// Signing in needs Google, so the database is told instead.
	sql := `PRAGMA busy_timeout = 5000;
INSERT INTO identities (issuer, subject, player, email) VALUES ('google', '1', 'ME', 'admin@example.com');
INSERT INTO brews (id, player, data) VALUES ('brew1', 'ME', '{"name":"Bolts","format":"sixty","deck":["Mountain","Mountain","Lightning Bolt"]}');
INSERT INTO games (id, meta, state) VALUES ('game1', '{"player":["ME","ME"],"ai":1,"for":"brew"}', 'x');
INSERT INTO seats (game, player) VALUES ('game1', 'ME');`
	if b, err := exec.Command("sqlite3", where, strings.ReplaceAll(sql, "ME", id)).CombinedOutput(); err != nil {
		fail("%v: %s", err, b)
	}
	js(`location.href='/admin'`)
	wait(`document.querySelectorAll('.admin table').length === 4`)
	shot("admin")
	for _, x := range []string{"event", "brew", "player"} {
		js(`document.querySelector('.admin td a[href^="/admin/` + x + `"]').click()`)
		wait(`location.pathname.startsWith('/admin/` + x + `/') && document.querySelector('.admin') && !document.querySelector('.totals')`)
		shot("admin-" + x)
		click("Back")
		wait(`document.querySelector('.totals')`)
	}
}

// longplay has two people get ready at different times, close the page, and come back
// by the link and from their first page to choose from the packs that lined up.
func longplay(addr string) {
	host := ctx
	guest, cancel := chromedp.NewContext(host, chromedp.WithNewBrowserContext())
	stops = append(stops, cancel)
	wide := func() {
		if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
			fail("the page is too wide")
		}
	}
	click("Draft with friends")
	at("/friend/", `document.querySelector('#link')`)
	js(`(()=>{const d=document.querySelector('#of');d.value='TRK';if(!d.value)d.selectedIndex=3;d.dispatchEvent(new Event('change'))})()`)
	time.Sleep(300 * time.Millisecond)
	js(`document.querySelector('#long').click()`)
	wait(`document.title.startsWith('Longplay: ')`)
	js(`document.querySelector('#friendly').click()`)
	time.Sleep(300 * time.Millisecond)
	wait(`document.querySelector('#friendly').checked`)
	fmt.Println(js(`document.title`))
	url := js(`document.querySelector('#link').value`)

	ctx = guest
	size := []int64{1360, 820}
	if *phone {
		size = []int64{390, 844}
	}
	if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(size[0], size[1], 1, *phone), chromedp.Navigate(url)); err != nil {
		fail("%v", err)
	}
	wait(`document.querySelector('#name')&&/invited to Longplay: /.test(document.body.innerText)`)
	shot("long-invited")
	js(`document.querySelector('#name').value='Guest'`)
	js(`document.querySelector('form').requestSubmit()`)
	wait(`document.querySelectorAll('.seat').length===3`)
	click("I’m ready")
	wait(`/You can close this page/.test(document.body.innerText)`)
	time.Sleep(300 * time.Millisecond)
	shot("long-ready")
	wide()
	js(`location.href='/'`)
	wait(`location.pathname==='/'&&/In progress/i.test(document.body.innerText)`)
	shot("long-home")
	wide()

	ctx = host
	wait(`document.querySelectorAll('.seat.sure').length===1`)
	shot("long-lobby")
	wide()
	click("Start now with 2 people")
	at("/pod/", `document.querySelector('.pack .card')`)
	ctx = guest
	if err := chromedp.Run(ctx, chromedp.Navigate(url)); err != nil {
		fail("%v", err)
	}
	at("/pod/", `document.querySelector('.pack .card')`)
	late, gone := chromedp.NewContext(host, chromedp.WithNewBrowserContext())
	ctx = late
	if err := chromedp.Run(ctx, emulation.SetDeviceMetricsOverride(size[0], size[1], 1, *phone), chromedp.Navigate(url)); err != nil {
		fail("%v", err)
	}
	wait(`document.querySelector('#name')&&/already started/.test(document.body.innerText)`)
	js(`document.querySelector('#name').value='Late'`)
	js(`document.querySelector('form').requestSubmit()`)
	wait(`/This draft has started/.test(document.body.innerText)`)
	shot("long-late")
	gone()
	for n, done := 0, 0; done < 2; n++ {
		if n > 80 {
			fail("the draft does not end")
		}
		ctx = map[bool]context.Context{true: guest, false: host}[n%2 == 0]
		if done = 0; js(`location.pathname.startsWith('/event/')`) == "true" {
			ctx = map[bool]context.Context{true: host, false: guest}[n%2 == 0]
			wait(`location.pathname.startsWith('/event/')`)
			break
		}
		js(`location.href='/'`)
		wait(`location.pathname==='/'&&document.querySelector('.menu')`)
		js(`[...document.querySelectorAll('.menu button')].find(b=>/Draft with/.test(b.textContent)&&/Longplay/.test(b.textContent)).click()`)
		picks := 0
		for ; ; picks++ {
			wait(`location.pathname.startsWith('/event/')||/No pack for you/.test(document.body.innerText)||document.querySelector('.pack .card')`)
			if js(`!!document.querySelector('.pack .card')`) != "true" {
				break
			}
			if picks == 1 && n < 3 {
				shot("long-draft")
			}
			was := js(`document.querySelector('.bar p').textContent.split('·')[0]`)
			js(`document.querySelector('.pack .card').click()`)
			js(`document.querySelector('.draft .main').click()`)
			wait(`location.pathname.startsWith('/event/')||/No pack for you/.test(document.body.innerText)||document.querySelector('.bar p')?.textContent.split('·')[0]!==` + fmt.Sprintf("%q", was))
		}
		fmt.Println("picks in this visit:", picks)
		if n == 2 {
			time.Sleep(300 * time.Millisecond)
			if js(`document.querySelectorAll('.next .standings tbody tr').length===7&&/Picking from \d/.test(document.querySelector('.next .standings').textContent)`) != "true" {
				fail("the others are not shown")
			}
			shot("long-idle")
			wide()
		}
	}
	for i, c := range []context.Context{guest, host} {
		ctx = c
		if js(`location.pathname.startsWith('/event/')`) != "true" {
			fail("somebody has no deck to build")
		}
		click("Play this deck")
		at("/pod/", `document.querySelector('.next')`)
		time.Sleep(500 * time.Millisecond)
		shot(fmt.Sprintf("long-round-%d", i))
		wide()
	}
	// The host cancels the draft for both, and then an event of their own.
	home := func() {
		js(`location.href='/'`)
		wait(`location.pathname==='/'&&document.querySelector('.kept .end')`)
	}
	home()
	time.Sleep(300 * time.Millisecond)
	shot("long-cancel")
	wide()
	js(`document.querySelector('.kept .end').click()`)
	wait(`document.querySelector('dialog .quit')`)
	time.Sleep(300 * time.Millisecond)
	shot("long-quit")
	click("Cancel it for everybody")
	wait(`!document.querySelector('.kept')`)
	ctx = guest
	wait(`location.pathname==='/'&&/canceled this draft/.test(document.querySelector('#toast').textContent)`)
	ctx = host
	started := js(`fetch('/api/events',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({kind:'sealed',sets:Array(6).fill('TRK')})}).then(r=>r.status)`)
	js(`location.href='/draft'`)
	wait(`document.querySelector('.kept .end')`)
	js(`document.querySelector('.kept .end').click()`)
	click("Cancel the draft")
	wait(`location.pathname==='/draft'&&document.querySelector('.set')&&!document.querySelector('.kept')`)
	fmt.Println("canceled a draft and an event", started)
}

// pair has two people in browsers of their own meet in a lobby and draft: first as
// it should go, and then with a host whose connection has died without a word, as it
// does on a phone that was away, while the guest is the one who starts.
func pair(addr string) {
	host := ctx
	guest, cancel := chromedp.NewContext(host, chromedp.WithNewBrowserContext())
	stops = append(stops, cancel)
	for n, deaf := range []bool{false, true} {
		ctx = host
		js(`location.href='/'`)
		at("/", `document.querySelector('.menu')`)
		click("Play a game with friends")
		at("/friend/", `document.querySelector('#link')`)
		js(`document.querySelector('input[value=draft]').click()`)
		wait(`document.querySelector('#of').offsetParent&&document.querySelectorAll('.seat').length>1`)
		url := js(`document.querySelector('#link').value`)
		ctx = guest
		if err := chromedp.Run(ctx, chromedp.Navigate(url)); err != nil {
			fail("%v", err)
		}
		if n == 0 {
			wait(`document.querySelector('#name')`)
			js(`document.querySelector('#name').value='Guest'`)
			js(`document.querySelector('form').requestSubmit()`)
		}
		wait(`document.querySelectorAll('.seat').length===3`)
		first, last := guest, host
		if deaf {
			first, last = host, guest
		}
		ctx = first
		wait(`document.querySelectorAll('.seat').length===3`)
		click("I’m ready")
		ctx = last
		wait(`document.querySelectorAll('.seat.sure').length===1`)
		if deaf {
			ctx = host
			wait(`/Waiting for the others/.test(document.body.innerText)`)
			js(`sockets.forEach(s=>{s.onmessage=s.onclose=null})`)
			ctx = last
		}
		click("Start with")
		for _, c := range []context.Context{guest, host} {
			ctx = c
			at("/pod/", `document.querySelector('.pack .card')`)
		}
		if js(`sockets.filter(s=>s.readyState===1&&s.url.includes('/lobby/')).length`) != "0" {
			fail("the lobby is still connected")
		}
		fmt.Println("both draft; the host was deaf:", deaf)
	}
}

// watch has somebody look at a game through a link that the player makes, until it is taken back.
func watch(addr string) {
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
	post("/api/session", `{"name":"Absent"}`)
	var l struct{ Code string }
	json.Unmarshal([]byte(post("/api/lobby", `{"kind":"regular"}`)), &l)
	post("/api/lobby/"+l.Code, `{"ready":{"deck":"Red"}}`)
	js(`(async()=>{const u=await import('/js/util.js'),r=await import('/js/router.js');const at='lobby/` + l.Code + `';await u.api(at+'/enter',{});const g=await u.api(at,{ready:{deck:'Blue'}});await r.go('/game/'+g.game)})()`)
	wait(`document.querySelector('.prompt')?.textContent`)
	name := js(`document.querySelector('.player.me .who').textContent`)
	host := ctx
	if *phone {
		click("☰")
	}
	wait(`document.querySelector('.share summary').offsetParent`)
	js(`document.querySelector('.share summary').click()`)
	click("Make a link")
	wait(`document.querySelector('.share input')`)
	shot("watch-link")
	if js(`document.documentElement.scrollWidth>innerWidth`) == "true" {
		fail("the link is too wide")
	}
	url := js(`document.querySelector('.share input').value`)

	guest, cancel := chromedp.NewContext(host, chromedp.WithNewBrowserContext())
	stops = append(stops, cancel)
	ctx = guest
	if *phone {
		if err := chromedp.Run(ctx, chromedp.EmulateViewport(390, 844, chromedp.EmulateMobile)); err != nil {
			fail("%v", err)
		}
	}
	if err := chromedp.Run(ctx, chromedp.Navigate(url)); err != nil {
		fail("%v", err)
	}
	wait(`document.querySelector('#name')&&/lets you watch/.test(document.body.innerText)`)
	js(`document.querySelector('#name').value='Guest'`)
	js(`document.querySelector('form').requestSubmit()`)
	wait(fmt.Sprintf(`document.title.startsWith('Watching %s')&&document.querySelectorAll('.hand:not(.opp) .card b').length>=7`, name))
	if n := js(`document.querySelectorAll('.hand.opp .card b').length`); n != "0" {
		fail("%s cards of the opponent can be seen", n)
	}
	if s := js(`[...document.querySelectorAll('.ask .buttons button')].map(b=>b.textContent).join()`); s != "Leave" {
		fail("somebody who watches can press %s", s)
	}
	if js(`[...document.querySelectorAll('.opts .quiet,.share')].some(e=>e.offsetParent)`) == "true" {
		fail("somebody who watches can concede or share")
	}
	shot("watching")
	ctx = host
	wait(`/1 watches your side/.test(document.querySelector('.share .who').textContent)`)
	shot("watched")
	if *phone {
		js(`[...document.querySelectorAll('dialog .main')].find(b=>b.textContent==='Close').click()`)
		wait(`!document.querySelector('dialog[open]')`)
		time.Sleep(200 * time.Millisecond)
	}
	if js(`!!document.querySelector('.ask .buttons .main')`) == "true" { // it is this one's turn to decide on a hand
		seq := js(`document.querySelector('.log').children.length`)
		js(`document.querySelector('.ask .buttons .main').click()`)
		wait(`!/Keep/.test(document.querySelector('.ask .buttons').textContent)`)
		ctx = guest
		wait(`document.querySelector('.prompt').textContent.startsWith('Absent')||document.querySelector('.log').children.length!==` + seq)
		ctx = host
	}
	if *phone {
		click("☰")
	}
	click("Stop sharing")
	wait(`!document.querySelector('.share input')`)
	ctx = guest
	at("/", `document.querySelector('.menu')`)
	fmt.Println("watched a game")
	ctx = host
}
