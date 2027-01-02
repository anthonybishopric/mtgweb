// The duel: draws the views the server sends, animates between them, and turns
// clicks into answers. All rules live on the server; this only offers what the
// current decision lists.
import { h, api, toast, wait, calm, dialog, setting, setSetting } from './util.js';
import { avatar, dress as portray } from './avatar.js';
import { lines, named } from './log.js';
import { gaze } from './gaze.js';
import { learn, face, faceOf, printed, defOf, symbols, pip, drawCard, previewOn, hidePreview, cardButton } from './cards.js';

const Z = { NONE: 0, LIBRARY: 1, HAND: 2, FIELD: 3, GRAVE: 4, EXILE: 5, STACK: 6, COMMAND: 9 };
const PHASES = [['Upkeep', [0, 1]], ['Draw', [2]], ['Main 1', [3]], ['Attack', [4, 5]], ['Block', [6]], ['Damage', [7, 8, 9]], ['Main 2', [10]], ['End', [11, 12]]];
const COUNTERS = { P1P1: '+1/+1', M1M1: '−1/−1' };
const MARKS = { ring: 'Ring', speed: 'speed', blessing: 'city’s blessing', dungeons: 'dungeons done' };
const SORTS = [['Creature', 'creatures'], ['Instant', 'instants'], ['Sorcery', 'sorceries'], ['Artifact', 'artifacts'], ['Enchantment', 'enchantments'], ['Planeswalker', 'planeswalkers'], ['Battle', 'battles'], ['Land', 'lands']];
const WHERE = { 1: 'library', 2: 'hand', 4: 'graveyard', 5: 'exile', 9: 'command zone' };

// What counts in combat, and pictures of it: a sword, two swords, a skull, a hoof and a heart.
const TRAITS = [
  ['First Strike', 'first', '.......## ......### .....###. #...###.. ##.###... .####.... ..##..... .####.... ##..#....'],
  ['Double Strike', 'double', '##.....## ###...### .###.###. ..#####.. ...###... #.#####.# .###.###. .##...##. #..#.#..#'],
  ['Deathtouch', 'death', '.#######. ######### #..###..# #..###..# ####.#### .#######. ..#.#.#.. ..#####.. .........'],
  ['Trample', 'trample', '.##...##. ###...### ###...### ####.#### ####.#### ####.#### ####.#### .###.###. ..#...#..'],
  ['Lifelink', 'life', '......... .##...##. ####.#### ######### ######### .#######. ..#####.. ...###... ....#....'],
];
function trait([name, cls, dots]) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  svg.setAttribute('viewBox', '-1 -1 11 11');
  svg.setAttribute('class', cls);
  p.setAttribute('d', dots.split(' ').flatMap((r, y) => [...r].map((c, x) => c === '#' ? `M${x} ${y}h1v1h-1z` : '')).join(''));
  svg.append(p);
  return h('i', { title: name }, svg);
}

/** A crown, to put on somebody's head. */
function crown() {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', 'crown');
  svg.setAttribute('viewBox', '0 0 13 9');
  svg.setAttribute('role', 'img');
  svg.setAttribute('aria-label', 'Monarch');
  svg.toggleAttribute('hidden', true);
  for (const [fill, d] of [['#2a1a05', 'M0 0h3v1h1v1h1V1h1V0h3M0 0v9h13V0h-3v1H9v1H8V1H7V0H6v1H5v1H4V1H3V0z'], ['#ffce3a', 'M1 1h1v2h1v1h1V3h1V2h1V1h1v1h1v1h1v1h1V3h1V1h1v7H1z'], ['#e5484d', 'M6 5h1v2H6z'], ['#fff3b0', 'M2 5h1v1H2zM10 5h1v1h-1z']]) {
    const p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    p.setAttribute('fill', fill);
    p.setAttribute('d', d);
    svg.append(p);
  }
  return svg;
}

/** The icon of a picture in a frame. */
function frame() {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  svg.setAttribute('viewBox', '0 0 16 16');
  p.setAttribute('d', 'M1 2h14v12H1zM3 4v8h10V4zM4 11l3-4 2 2 1-1 2 3zM10 5h2v2h-2z');
  p.setAttribute('fill-rule', 'evenodd');
  svg.append(p);
  return svg;
}

/**
 * Shows a game: one's own, or with watch the one that a link of that code shows, in which nothing can be done.
 * With replay it is a finished game of one's own, to go to and fro in.
 */
export function duel(root, gameId, { onLeave, onReplay, watch, replay, title }) {
  if (replay) watch = 'replay'; // nothing can be done in that either
  const reel = replay && { at: 0, moves: [], side: null, open: false, playing: false, busy: false, jump: false };
  let ws, worker, closed = false, retry = 500;
  let view = null, me = 0;        // the last view drawn
  let lit = null;               // the item of the stack whose targets are marked, if not the top one
  let decision = null;            // what this person has to answer now
  let picked = [], pairs = [];
  let group = [];                 // creatures that were tapped, and wait for what they attack or block
  let lastSeq = -1;
  let yieldTurn = -1;             // pass everything until this turn is over
  let menu = null;                // the open menu, on a phone
  let waits = false;              // for somebody who may take as long as they like
  let pace = '';                  // with other people: 'long' if everybody takes the time they like, or 'clock'
  let claimAt = null, claimTimer; // when the win can be claimed from somebody who left
  const els = new Map();          // card id -> element, kept across redraws
  const queue = [];
  let drawing = false;
  let faces = []; // the avatars of all seats
  let scene = null; // the painting of a land that lies behind the board
  let slow = false;               // whether this person wants more time to see what happens
  let tempo = 1;                  // how many times longer than usual everything takes to show
  const beat = ms => ms * tempo;
  let foes = [];                  // the opponents who still play, in the order they sit
  let looked = -1;                // the turn in which this person chose whom to look at
  let aims = new Map();           // attacker -> whom or what it is sent at, if there are several
  let toldOut = false;
  let taped = false;              // whether the game can be watched again when it is over

  const $ = {};
  const side = (who, seat) => { // seat is a function, because one's own is not known yet
    const s = {};
    s.life = h('b.life');
    s.name = h('span.who');
    s.face = avatar();
    s.counts = h('span.counts');
    s.brief = h('span.brief'); // instead of the piles, where there is no room for them
    s.mana = h('span.floating', { title: 'Mana not spent yet. Most of it is lost when the step ends.' });
    s.bar = h('button.player.' + who, { type: 'button', onclick: () => clickPlayer(seat()) }, h('span.head', null, s.face, s.crown = crown()), s.life, h('span', null, s.name, s.counts, s.brief), s.mana);
    s.lands = h('div.row.lands');
    s.creatures = h('div.row.creatures');
    s.grave = h('button.pile', { type: 'button', title: 'Graveyard', onclick: () => showPile(seat()) });
    s.library = h('button.pile.lib', { type: 'button', title: 'Library', onclick: () => showKnown(seat()) });
    s.command = h('div.zone', { title: 'Command zone' });
    return s;
  };
  $.me = side('me', () => me);
  $.hand = h('div.hand');
  const theirs = new Map(); // seat -> the side of an opponent
  const sideOf = p => p === me ? $.me : theirs.get(p);
  $.chips = h('nav.chips', { ariaLabel: 'Opponents', hidden: true });
  $.far = h('div.far');
  $.stack = h('div.stack');
  $.phases = h('ol.phases', null, PHASES.map(([n]) => h('li', null, n)));
  $.prompt = h('p.prompt'); $.buttons = h('div.buttons');
  $.log = h('ol.log');
  $.lines = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  $.lines.setAttribute('class', 'lines');
  $.table = h('section.table', null, $.scene = h('div.scene', { 'aria-hidden': 'true' }),
    $.chips, $.far, $.middle = h('div.middle', null, $.sky = h('button.sky', { type: 'button', hidden: true, onclick: () => toast($.sky.title) }), $.painter = h('button.painter', { type: 'button', hidden: true, title: 'About the painting behind the board', 'aria-label': 'About the painting behind the board', onclick: () => credit() }, frame()), $.phases, $.strip = h('div.ask.strip', { hidden: true })), $.me.creatures, $.me.lands,
    h('div.edge.own', null, $.me.bar, $.hand, h('div.piles', null, $.me.command, $.me.library, $.me.grave)), $.lines);
  const full = h('input', { type: 'checkbox', onchange: () => send({ t: 'full', seat: me, on: full.checked }) });
  const artBox = h('input', { type: 'checkbox', checked: setting('art', true), onchange: () => { setSetting('art', artBox.checked); els.forEach(e => { e.def = null; }); if (view) layout(view); } });
  const sceneBox = h('input', { type: 'checkbox', checked: setting('scene', true), onchange: () => { setSetting('scene', sceneBox.checked); setScene(); } });
  const mine = p => p === me && !watch; // whether this person plays there
  const many = () => view?.state.players.length > 2;
  const isOut = p => !!view?.state.players[p].out;
  const inFront = () => foes[look.front()] ?? foes[0];
  /** Whether a player's board is in sight. */
  const visible = p => p === me || p === inFront();

  const look = gaze($.far, {
    onTurn: off => off.forEach((d, i) => theirs.get(foes[i])?.chip.style.setProperty('--near', Math.max(0, 1 - Math.abs(d)))),
    onGrab: () => { looked = view?.state.turn ?? -1; hidePreview(); $.lines.replaceChildren(); },
    onRest: () => { if (view) { hints(); drawLines(); if (decision?.kind === 'attack') ask(); } },
  });
  look.hold($.far, e => !!e.target.closest('.row.wide'));
  look.hold($.chips);

  /** Turns to an opponent by itself, unless somebody prefers to look elsewhere this turn. */
  function turnTo(p, must) {
    if (p === me || looked === view?.state.turn && !must) return;
    look.look(foes.indexOf(p));
  }

  /** Gives every opponent a board, and takes away those of players who are out. */
  function seatFoes(s) {
    const n = s.players.length;
    for (let i = 1; i < n; i++) {
      const p = (me + i) % n;
      if (theirs.has(p)) continue;
      const r = side('opp', () => p);
      r.hand = h('div.hand.opp');
      r.board = h('div.foe', null, h('div.edge', null, r.bar, r.hand, h('div.piles', null, r.command, r.library, r.grave)), r.lands, r.creatures);
      r.chip = h('button.chip', { type: 'button', onclick: () => { looked = view.state.turn; sendAt({ k: 'p', i: p }); look.look(foes.indexOf(p)); } }, h('span.head', null, r.small = avatar(), r.crown2 = crown()), r.chipLife = h('b'), r.chipName = h('span'));
      theirs.set(p, r);
      rowsOf().forEach(scrolls);
    }
    const now = [...theirs.keys()].filter(p => !s.players[p].out);
    if (foes.length && now.join() === foes.join()) return;
    foes = now.length ? now : foes;
    $.far.replaceChildren(...foes.map(p => theirs.get(p).board));
    $.chips.replaceChildren(...[...theirs.values()].map(r => r.chip));
    $.chips.hidden = n < 3;
    $.table.classList.toggle('many', n > 2);
    look.seat(foes.map(p => theirs.get(p).board));
  }

  const concede = () => { if (confirm('Concede this duel?')) { menu?.close(); insist({ t: 'concede', seat: me }); } };
  const done = () => !!view && (view.state.over || isOut(me));
  /** Goes back to where the game was opened from. The game stays as it is, but not everybody has to wait for it. */
  const pause = () => {
    if (watch) { menu?.close(); onLeave(); return; }
    if (pace === 'clock' && !done() && !confirm('Leave for now? You can come back from the home page. But when it is up to you and you stay away for 10 minutes, the others can go on without you, and you lose.')) return;
    menu?.close();
    onLeave();
  };
  $.opts = h('div.opts', null, h('label', { title: 'Offer priority in every step, not only where it usually matters' }, full, 'Stop at every step'), h('label', null, artBox, 'Card art'), h('label', null, sceneBox, 'Painting behind the board'),
    $.leave = h('button.leave', { type: 'button', onclick: pause }, 'Leave for now'), $.concede = h('button.quiet', { type: 'button', onclick: concede }, 'Concede'));
  full.parentElement.hidden = !!watch;
  $.share = watch ? h('div', { hidden: true }) : h('details.share', { hidden: true });
  if (reel) $.opts.prepend($.sides3 = h('div.opts'));
  $.elsewhere = h('p.muted', { hidden: true }, 'Your choice is on the table.');
  root.replaceChildren(h('div.duel', null, $.table, h('aside', null,
    $.ask = h('div.ask', null, $.prompt, $.elsewhere, h('button.more', { type: 'button', ariaLabel: 'Menu', onclick: openMenu }, '☰'), $.buttons), h('h3', null, 'Stack'), $.stack, h('h3', null, 'Log'), $.log, $.share, $.opts)));

  // On a phone, a menu holds what is beside the table elsewhere.
  function openMenu() {
    if (!view || menu) return;
    // The log and the options are the same elements, so they are only lent.
    const lent = [$.log, $.share, $.opts].map(e => { const mark = document.createComment(''); e.replaceWith(mark); return () => mark.replaceWith(e); });
    $.sides = h('div.sides2');
    menu = dialog(h('header.bar', null, h('h2', null, 'Menu'), button(watch || done() ? 'Leave' : 'Leave for now', pause, '.leave'), button('Close', () => menu.close(), '.main')), $.sides, $.share, h('h3', null, 'Log'), $.log, $.opts);
    menu.classList.add('menu-duel');
    menu.addEventListener('close', () => { menu = null; lent.forEach(f => f()); });
    drawMenu();
    $.log.scrollTop = $.log.scrollHeight;
  }

  function drawMenu() {
    if (!menu) return;
    $.sides.replaceChildren(...[...theirs.keys(), me].map(p => {
      const pl = view.state.players[p], r = sideOf(p);
      return h('section', null, h('h3', null, `${pl.name}, ${pl.out ? 'out' : pl.life + ' life'}`), h('p.muted', null, r.counts.textContent + ` · ${pl.lib.length} in library`),
        button(`Graveyard ${pl.grave.length} · Exile ${pl.exile.length}`, () => showPile(p)),
        known(p).length ? button(`Known in library ${known(p).length}`, () => showKnown(p)) : null);
    }));
  }

  // ---- letting others watch

  let shared = null; // the code of the link, or '' if there is none
  function share(code, n) {
    const name = i => view?.state.players[i].name || 'a player', all = n.reduce((a, b) => a + b, 0);
    const watching = n.map((k, i) => k && `${k} ${k > 1 ? 'watch' : 'watches'} ${i === me ? 'your' : name(i) + '’s'} side`).filter(Boolean).join(', ');
    if (all && !share.all) toast(watching);
    share.all = all;
    $.share.hidden = false;
    const count = h('small', null, all ? ` ${all} watching` : '');
    if ($.share.firstChild && shared === code) { // what somebody may be copying stays as it is
      $.share.querySelector('summary small').replaceWith(count);
      $.share.querySelector('.who').textContent = watching;
      return;
    }
    shared = code;
    const url = `${location.origin}/watch/${code}`, link = h('input', { readOnly: true, value: url, ariaLabel: 'Link to watch', onfocus: () => link.select() });
    const copy = async () => { try { await navigator.clipboard.writeText(url); toast('Copied the link'); } catch { link.focus(); toast('Copy the selected link yourself'); } };
    $.share.replaceChildren(...[h('summary', null, 'Let others watch', count),
      h('p.muted', null, code ? 'Anyone with this link can watch and sees your hand, so don’t post it where your opponents read it.' : 'With a link, others can watch this game live from your side. They see your hand, but not those of your opponents.'),
      code ? h('div.buttons', null, link, button('Copy link', copy, '.main'),
        navigator.share && matchMedia('(pointer: coarse)').matches && button('Share', () => navigator.share({ title: 'Watch my game', url }).catch(() => {})),
        button('Stop sharing', () => send({ t: 'share', seat: me, on: false }), '.quiet')) : !done() && button('Make a link', () => send({ t: 'share', seat: me, on: true })),
      h('p.who.muted', null, watching)].filter(Boolean));
  }

  // ---- talking to the server

  // The person's last answer, until the server shows what came of it. If the
  // connection breaks before that, it is given again on the next one.
  let pending = null;
  let deaf = null, again = null; // timers: until a silent connection is given up, and until the next try

  function connect() {
    clearTimeout(again);
    again = null;
    ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/${reel ? 'replay' : watch ? 'watch' : 'game'}/${reel ? gameId : watch || gameId}`);
    ws.onmessage = e => {
      retry = 500;
      clearTimeout(deaf);
      deaf = null;
      const m = JSON.parse(e.data);
      if (m.t === 'here') return;
      if (m.t === 'faces') { faces = m.faces; scene = m.scene; setScene(); slow = !!m.slow; taped = !!m.taped; return; }
      if (m.t === 'replay') { roll(m); return; }
      if (m.t === 'error') { toast(m.error); return; }
      if (m.t === 'gone') { closed = true; toast(m.error); onLeave(); return; }
      if (m.t === 'away') { waits = !!m.long; pace = m.clock ? 'clock' : 'long'; away(m.left); return; }
      if (m.t === 'shared') { me = m.seat; share(m.code || '', m.watch); return; }
      if (m.ai) { think(m.view); return; }
      if (watch) { m.view.watch = true; m.view.asked = m.view.decision; delete m.view.decision; }
      if (reel) Object.assign(m.view, { at: m.at, jump: m.jump, stray: m.stray });
      queue.push(m.view);
      drain();
    };
    ws.onclose = lost;
  }

  function lost() {
    if (closed) return;
    ws.onclose = ws.onmessage = null;
    ws.close(); // which can take long to notice that nobody is there
    clearTimeout(deaf);
    deaf = null;
    waits = false;
    away(null);
    $.prompt.textContent = 'Reconnecting…';
    $.buttons.replaceChildren();
    again = setTimeout(connect, retry);
    retry = Math.min(retry * 2, 8000);
    worker?.terminate(); // the server will describe every card again
    worker = null;
  }

  /** Sends a message and expects to hear something back. It reports whether there was a connection. */
  function send(m) {
    if (ws.readyState !== 1) return false;
    ws.send(JSON.stringify(m));
    deaf ??= setTimeout(lost, 8000);
    return true;
  }
  function insist(m) { pending = { m, on: send(m) ? ws : null }; }

  // Looks after the connection while somebody thinks, and as soon as they return to the page.
  const check = () => {
    if (closed || document.hidden) return;
    if (again) connect(); else send({ t: 'here' });
  };
  const pulse = setInterval(check, 20000);
  document.addEventListener('visibilitychange', check);
  addEventListener('online', check);

  function away(left) {
    clearTimeout(claimTimer);
    claimAt = left == null ? null : performance.now() + left;
    if (!decision && view && !view.state.over) ask();
    if (left > 0) claimTimer = setTimeout(() => away(claimAt - performance.now()), Math.min(left, 15000));
  }

  let bot = 1; // the seat that the computer plays
  function think(v) {
    bot = v.you;
    if (!worker) {
      worker = new Worker('/js/ai-worker.js');
      worker.onmessage = ({ data }) => {
        if (data.error) { toast(data.error); console.error(data.error); if (data.fatal) return; }
        // If the AI fails, passing or choosing nothing keeps the game going.
        send({ t: 'answer', seat: bot, seq: data.seq, answer: data.answer || { picks: [0] } });
      };
    }
    worker.postMessage({ view: v, budget: 1200 });
  }

  function answer(a) {
    if (!decision) return;
    const d = decision;
    decision = null; picked = []; pairs = []; group = [];
    hidePreview();
    ask();
    insist({ t: 'answer', seat: me, seq: d.seq, answer: a });
  }

  // ---- going to and fro in a replay

  function roll(m) {
    reel.moves = m.moves || [];
    reel.side ??= m.seat;
    reel.can = m.open;
    reel.kept = m.kept;
    reel.busy = false;
    goTo(reel.at, true);
  }

  /** Asks for the game as it was after some moves. The page shows it when it comes. */
  function goTo(n, anyway) {
    n = Math.max(0, Math.min(n, reel.moves.length));
    if (reel.busy && !anyway) { reel.next = n; return; } // only the last wish counts
    reel.busy = true;
    reel.next = null;
    if (!send({ t: 'go', seat: reel.side, seq: n, on: reel.open })) reel.busy = false;
  }
  const stop = () => { reel.playing = false; };
  const steps = () => reel.moves.length;
  /** The number of moves at which something can be seen to have happened next, or before. */
  const nextStep = () => { let n = reel.at + 1; while (n < steps() && reel.moves[n - 1].q) n++; return Math.min(n, steps()); };
  const lastStep = () => { let n = reel.at - 1; while (n > 0 && reel.moves[n - 1].q) n--; return Math.max(n, 0); };
  const turns = () => reel.moves.flatMap((m, i) => m.t ? [i + 1] : []);
  const nextTurn = () => turns().find(n => n > reel.at) ?? steps();
  const lastTurn = () => turns().findLast(n => n < reel.at - 1) ?? 0; // from the middle of a turn, to its beginning
  const step = to => { stop(); goTo(to()); };

  function playOn() {
    reel.playing = !reel.playing;
    if (reel.playing) goTo(reel.at >= steps() ? 0 : nextStep());
    controls();
  }

  /** What follows once a view has been drawn. */
  async function rolled(v) {
    reel.at = v.at;
    reel.busy = false;
    reel.stray = v.stray;
    controls();
    if (reel.next != null) { goTo(reel.next); return; }
    if (!reel.playing) return;
    if (reel.at >= steps()) { stop(); controls(); return; }
    await new Promise(f => setTimeout(f, beat(700)));
    if (reel.playing && !reel.busy && !closed) goTo(nextStep());
  }

  function controls() {
    if (!view) return;
    const s = view.state, l = s.players;
    $.prompt.replaceChildren(s.over ? (s.winner < 0 ? 'The game ends in a draw' : `${l[s.winner].name} wins`) : s.setup ? 'Opening hands' : `Turn ${s.turn}: ${l[s.active].name}`,
      ...(reel.stray ? [h('small.reason', null, 'Cards have been corrected since, so this part may differ from what happened.')] : []));
    if (!$.reel) {
      const b = (sign, name, f, cls = '') => h('button' + cls, { type: 'button', title: name, ariaLabel: name, onclick: f }, sign);
      $.reel = h('div.reel', null,
        $.slide = h('input', { type: 'range', min: 0, ariaLabel: 'Move', oninput: () => { stop(); goTo(+$.slide.value); } }),
        h('div.buttons', null, b('«', 'Back a turn', () => step(lastTurn)), b('‹', 'Back a move', () => step(lastStep)), $.play = b('', '', playOn, '.main'), b('›', 'Next move', () => step(nextStep)), b('»', 'Next turn', () => step(nextTurn))));
      $.sides3.replaceChildren(...(reel.can ? [
        h('label', null, 'Seen by ', h('select', { onchange: e => { reel.side = +e.target.value; goTo(reel.at); } }, ...l.map((p, i) => h('option', { value: i, selected: i === reel.side }, p.name)))),
        h('label', null, h('input', { type: 'checkbox', checked: reel.open, onchange: e => { reel.open = e.target.checked; goTo(reel.at); } }), 'All hands open'),
      ] : [h('p.muted', null, 'You see your own side until the tournament is over.')]),
      h('label', { title: 'Other replays are deleted after 90 days' }, h('input', { type: 'checkbox', checked: !!reel.kept, onchange: async e => {
        const box = e.target;
        try { await api(`replays/${gameId}/keep`, { on: box.checked }); toast(box.checked ? 'This replay is kept for good' : 'This replay is deleted 90 days after the game'); } catch (x) { box.checked = !box.checked; toast(x.message); }
      } }), 'Keep this replay'));
    }
    $.slide.max = steps();
    if (document.activeElement !== $.slide || reel.next == null) $.slide.value = reel.at;
    $.play.textContent = reel.playing ? 'Pause' : 'Play';
    $.play.title = $.play.ariaLabel = reel.playing ? 'Pause' : 'Play';
    if ($.reel.parentElement !== $.buttons) $.buttons.replaceChildren($.reel);
  }

  // ---- showing views, one at a time

  async function drain() {
    if (drawing) return;
    drawing = true;
    while (queue.length && !closed) {
      const v = queue.shift();
      try { await show(v); } catch (e) { console.error(e); }
    }
    drawing = false;
  }

  async function show(v) {
    learn(v.defs);
    if (v.jump) { // nothing leads from what is on the table to this
      if (me !== v.you) { theirs.clear(); foes = []; }
      view = null;
      lastSeq = -1;
      $.log.replaceChildren();
    }
    me = v.you;
    decision = null;
    const first = !view;
    // Others who wait for this person should not wait for a long row of pictures too.
    tempo = slow && !(pace === 'clock' && queue.length > 3) ? 2 : 1;
    $.table.style.setProperty('--tempo', tempo);
    const events = (v.state.events || []).filter(e => e.seq > lastSeq);
    if (events.length) lastSeq = events.at(-1).seq;
    if (!first) await play(events.filter(e => e.m !== 'Phase'), v);
    layout(v);
    log(events, v);
    if (!first && !calm()) await wait(beat(queue.length ? 60 : 160));
    if (reel) { if (first) title?.(`Replay: ${v.state.players.map(p => p.name).join(' against ')}`); if (many()) turnTo(v.state.active); ask(); rolled(v); return; }
    if (v.state.over) { finish(v); return; }
    if (isOut(me) && !toldOut && !watch) { toldOut = true; isOver(); }
    const { m, on } = pending || {};
    if (m && on !== ws && (m.t === 'concede' || v.decision?.seq === m.seq)) { insist(m); return; } // it did not arrive
    pending = null;
    decision = v.decision || null;
    if (watch && first) title?.(`Watching ${v.state.players[me].name}`);
    aims = new Map();
    picked = []; pairs = []; group = [];
    if (decision && autoAnswer(v)) return;
    if (many()) faceThem(v);
    ask();
  }

  /** Looks at whom a question is about, if they are all with one opponent. */
  function faceThem(v) {
    const d = decision;
    if (!d) return;
    if (d.kind === 'block') { turnTo(v.state.active, true); return; }
    if (d.kind !== 'choose') return;
    const at = new Set(d.options.map(o => !o.ref ? -1 : o.ref.k === 'p' ? o.ref.i : o.ref.k === 'c' && v.state.cards[o.ref.i].zone === Z.FIELD ? v.state.cards[o.ref.i].ctl : -1));
    if (at.size === 1 && !at.has(-1)) turnTo([...at][0], true);
  }

  function autoAnswer(v) {
    if (yieldTurn !== v.state.turn) { yieldTurn = -1; return false; }
    if (decision.kind === 'priority' && !v.state.stack?.length) { answer({ picks: [0] }); return true; }
    if (decision.kind === 'attack') { answer({}); return true; }
    return false;
  }

  // ---- layout, with cards sliding from where they were

  function el(id) {
    let e = els.get(id);
    if (!e) {
      e = h('button', { type: 'button', onclick: () => clickCard(id) });
      e.dataset.id = id;
      e.def = null; // not drawn yet; '' is a hidden card
      previewOn(e, () => faceOf(view?.state.cards[id]), () => describe(id));
      els.set(id, e);
    }
    return e;
  }

  function describe(id) {
    const now = view?.now[id];
    const c = view?.state.cards[id];
    const lead = view?.state.commanders?.find(m => m.c === id);
    const led = !lead ? [] : [lead.casts && c.zone === Z.COMMAND ? `costs ${2 * lead.casts} more to cast from here` : '', ...lead.dmg.map((n, p) => n && `${n} combat damage to ${view.state.players[p].name} as a commander`)].filter(Boolean);
    if (!now) return led.join(', ');
    const cnt = Object.entries(c.cnt || {}).map(([k, n]) => `${n} ${COUNTERS[k] || k.toLowerCase()} counter${n > 1 ? 's' : ''}`);
    const creature = now.types?.includes('Creature'), n = c.notes || {};
    const chosen = [n.type, n.type2, ...['white', 'blue', 'black', 'red', 'green'].filter((_, i) => n.col & 1 << i), ...(n.name || '').split('\n')].filter(Boolean);
    return [chosen.length ? `Chosen: ${chosen.join(', ')}` : '', now.name ? `Now named ${now.name}` : '', now.inten != null ? `Intensity ${now.inten}` : '', creature ? `Now ${now.p}/${now.t}` : '', c.dmg ? `${c.dmg} damage` : '', ...(now.kw || []).map(k => k.replace('Landwalk:', '') + (k.startsWith('Landwalk:') ? 'walk' : '')), ...cnt, ...led, ...(c.mark || '').split(' ').filter(m => m && !m.startsWith('door')), now.sick ? 'summoning sick' : ''].filter(Boolean).join(' · ');
  }

  /** Puts elements into a row. Those that were in it already stay where they are on the page, or they would lose the focus and :hover. */
  function lay(row, l) {
    const all = new Set(l);
    for (const e of [...row.childNodes]) if (!all.has(e)) e.remove();
    l.forEach((e, i) => { if (row.childNodes[i] !== e) row.insertBefore(e, row.childNodes[i] || null); });
  }

  /** How far the style lifts a card of the hand, unless it is sliding. */
  function lifted(e) {
    if (e.parentElement !== $.hand || e.getAnimations().some(a => !a.transitionProperty && a.effect?.getKeyframes().some(k => 'translate' in k))) return 0;
    return parseFloat(getComputedStyle(e).translate.split(' ')[1]) || 0;
  }

  const groups = new Map(); // what is attached to something, with that
  function layout(v) {
    const before = new Map();
    for (const [id, e] of els) if (e.isConnected) { const r = e.getBoundingClientRect(); before.set(id, { left: r.left, top: r.top, width: r.width, hand: e.parentElement === $.hand, up: lifted(e) }); }
    const s = v.state;
    const old = view?.state;
    view = v;
    seatFoes(s);

    const attached = new Map(); // host -> what is attached to it
    for (const id of s.field) {
      const a = s.cards[id].att;
      if (a?.k === 'c' && s.cards[a.i]?.zone === Z.FIELD) attached.set(a.i, [...(attached.get(a.i) || []), id]);
    }
    const scrolled = [];
    for (const p of s.players.keys()) {
      const r = sideOf(p), pl = s.players[p];
      const creatures = [], lands = [];
      for (const id of s.field) {
        const c = s.cards[id];
        if (c.att?.k === 'c' && s.cards[c.att.i]?.zone === Z.FIELD) continue;
        const holder = attached.get(id);
        if (c.ctl !== p) continue;
        let node = el(id);
        if (holder) {
          if (!groups.has(id)) groups.set(id, h('div.group'));
          lay(groups.get(id), [...holder.map(el), node]);
          node = groups.get(id);
        }
        (v.now[id]?.types?.includes('Creature') ? creatures : lands).push(node);
      }
      lands.sort((a, b) => (rank(a) - rank(b)));
      for (const [row, l] of [[r.creatures, creatures], [r.lands, lands]]) {
        scrolled.push([row, row.scrollLeft]);
        lay(row, l);
      }
      if (r.life.textContent !== '' && +r.life.textContent !== pl.life && !calm()) r.life.animate({ scale: [1.6, 1] }, { duration: beat(350), easing: 'ease-out' });
      r.life.textContent = pl.life;
      r.name.textContent = pl.name;
      portray(r.face, faces[p], pl.name);
      r.counts.textContent = [`${pl.hand.length} in hand`, pl.poison && `${pl.poison} poison`, pl.shards && `${pl.shards} shards`, ...Object.entries(pl.cnt || {}).map(([k, n]) => n && `${n} ${k.toLowerCase()}`),
        ...(s.commanders || []).map(m => m.dmg[p] && `${m.dmg[p]} of 21 from ${many() ? s.players[s.cards[m.c]?.own]?.name + '’s ' : ''}${(face(s.cards[m.c]?.def)?.name || 'commander').split(',')[0]}`),
        s.monarch === p + 1 && 'monarch', s.holder === p + 1 && 'initiative', ...Object.entries(pl.marks || {}).filter(([k, n]) => n && MARKS[k]).map(([k, n]) => MARKS[k] + (n > 1 || k === 'speed' ? ' ' + n : '')),
        pl.dungeon && face(pl.dungeon)?.name].filter(Boolean).join(' · ');
      r.bar.title = r.counts.textContent;
      const pool = [...'WUBRGC'].map((c, i) => [c, pl.pool?.[i] || 0]).filter(([, n]) => n);
      const held = pl.held || []; // may be spent only on some things
      r.mana.hidden = !pool.length && !held.length;
      r.mana.replaceChildren(h('b', null, 'Mana'), ...pool.map(([c, n]) => h('span', null, ...(n > (pool.length > 1 ? 2 : 4) ? [`${n}×`, pip(c)] : Array.from({ length: n }, () => pip(c))))),
        ...held.map(m => h('span.held', { title: m.text ? `Only ${m.text}` : '' }, ...(m.n > 2 ? [`${m.n}×`, pip('WUBRGC'[m.c])] : Array.from({ length: m.n }, () => pip('WUBRGC'[m.c]))), h('small', null, m.text ? `only ${m.text}` : 'restricted'))));
      const hurt = Math.max(0, ...(s.commanders || []).map(m => m.dmg[p]));
      r.brief.replaceChildren(...[`Grave ${pl.grave.length}`, pl.exile.length && `Exile ${pl.exile.length}`, `Library ${pl.lib.length}`, pl.poison && `Poison ${pl.poison}`, pl.shards && `Shards ${pl.shards}`, hurt && `Cmdr ${hurt}/21`].filter(Boolean).map(t => h('span', null, t)));
      r.bar.classList.toggle('active', s.active === p);
      const next = faceOf(s.cards[pl.lib.at(-1)]); // the top card, if you know it
      const peek = next && h('div');
      if (peek) drawCard(peek, next);
      r.library.replaceChildren(...(peek ? [peek] : []), h('span', null, String(pl.lib.length)));
      r.library.title = peek ? `Library; the top card is ${next.name}` : 'Library';
      lay(r.command, (pl.command || []).map(el));
      r.command.hidden = !pl.command?.length;
      const top = pl.grave.at(-1);
      const size = r.grave.querySelector(':scope > span') || h('span');
      size.textContent = pl.grave.length;
      lay(r.grave, [...(top != null ? [el(top)] : []), size]);
      r.grave.title = `Graveyard, ${pl.grave.length}, and exile, ${pl.exile.length}`;
    }
    // Beside the hand lies what can be played from the graveyard, exile or a library.
    const away = v.decision?.kind !== 'priority' ? [] : v.decision.options.filter(o => o.ref?.k === 'c' && !byHand(o)).map(o => o.ref.i)
      .filter(id => [Z.LIBRARY, Z.GRAVE, Z.EXILE].includes(s.cards[id].zone) && defOf(s.cards[id]));
    lay($.hand, [...new Set([...s.players[me].hand, ...away])].map(el));
    for (const [p, r] of theirs) {
      const pl = s.players[p];
      lay(r.hand, pl.hand.map(el));
      if (!many()) continue;
      portray(r.small, faces[p], pl.name);
      if (r.chipLife.textContent && r.chipLife.textContent !== String(pl.life) && !pl.out && !calm()) r.chipLife.animate({ scale: [1.6, 1] }, { duration: beat(350), easing: 'ease-out' });
      r.chipLife.textContent = pl.out ? '✕' : pl.life;
      r.chipName.textContent = pl.name;
      r.chip.title = pl.out ? 'Out of the game' : r.counts.textContent;
      r.chip.disabled = !!pl.out;
      r.chip.classList.toggle('active', s.active === p);
    }
    $.leave.textContent = watch || done() ? 'Leave' : 'Leave for now';
    $.concede.hidden = !!watch || done();
    const casting = s.cards.filter(c => c.zone === Z.STACK && !(s.stack || []).some(i => i.src.i === c.id));
    if ($.stack.matches(':hover')) hidePreview(); // what is under the pointer is drawn anew
    $.stack.replaceChildren(
      ...casting.map(c => h('div.item', null, el(c.id), h('span', null, 'Casting…'))),
      ...(s.stack || []).toReversed().map(i => {
        const spell = i.kind === 'spell';
        const node = spell ? el(i.src.i) : h('span.dot');
        const words = h('span', null, i.text || 'Ability');
        const tg = [...new Set(aimedAt(i).map(r => named(r, v, true)))].join(', ');
        const item = h('button.item', { type: 'button', onclick: () => clickStack(i.id) }, node, words);
        words.append(...[tg && h('b', null, '→ ' + tg), tg && many() && h('small', { hidden: true }, 'Tap to look there')].filter(Boolean));
        // The picture of a spell shows its card already.
        previewOn(spell ? words : item, () => faceOf(view?.state.cards[i.src.i]) || face(i.def), () => describe(i.src.i));
        item.dataset.stack = i.id;
        return item;
      }));

    for (const [id, e] of els) if (!e.isConnected && s.cards[id]?.zone !== Z.LIBRARY) els.delete(id);
    for (const [id, e] of groups) if (!e.isConnected) groups.delete(id);
    for (const [id, e] of els) {
      const c = s.cards[id];
      if (!c || !e.isConnected) continue;
      const f = faceOf(c), def = f ? f.name + '|' + defOf(c) + '|' + f.art : '';
      if (e.def !== def) {
        const flip = e.def != null && def;
        drawCard(e, f);
        e.def = def;
        if (flip && !calm()) e.animate({ rotate: ['y 90deg', 'y 0deg'] }, { duration: beat(260), easing: 'ease-out' });
      }
      dress(id, e, c, v);
    }

    scrolled.forEach(([row, at]) => fit(row, at));

    // First-Last-Invert-Play: each card starts where it was and slides to where it is.
    if (old && !calm()) {
      for (const [id, e] of els) {
        if (!e.isConnected) continue;
        const to = e.getBoundingClientRect();
        let from = before.get(id);
        if (!from) {
          const c = s.cards[id];
          const src = old.cards[id] ? sideOf(c.own).library : null;
          if (!src) { e.animate({ scale: [0.3, 1], opacity: [0, 1] }, { duration: beat(260), easing: 'ease-out' }); continue; }
          from = src.getBoundingClientRect();
        }
        // A card that stays in the hand has not moved because the pointer lifts it.
        const up = lifted(e), dx = from.left - to.left, dy = from.top - (to.top - up);
        if (Math.abs(dx) + Math.abs(dy - (from.hand && e.parentElement === $.hand ? from.up : 0)) < 2 || !to.width) continue;
        const far = Math.hypot(dx, dy);
        e.animate({ translate: [`${dx}px ${dy}px`, `0 ${up}px`], scale: [Math.min(from.width / to.width, 3) || 1, 1], zIndex: [5, 5] },
          { duration: beat(Math.min(220 + far * 0.35, 520)), easing: 'cubic-bezier(.2,.8,.25,1)' });
      }
    }
    $.phases.querySelectorAll('li').forEach((li, i) => li.classList.toggle('on', PHASES[i][1].includes(s.phase)));
    $.phases.classList.toggle('mine', s.active === me);
    drawMenu();
    drawSky(s.day);
    drawCrown(s.monarch);
    drawLines();
  }

  /** Puts the crown on the monarch's head; n is the player's number plus one. */
  function drawCrown(n) {
    for (const [p, r] of [[me, $.me], ...theirs]) for (const c of [r.crown, r.crown2]) if (c) c.toggleAttribute('hidden', n !== p + 1);
  }

  /** Shows whether it is day or night, if the game keeps track of it. */
  function drawSky(day) {
    $.table.classList.toggle('night', day === 'night');
    $.table.classList.toggle('day', day === 'day');
    $.sky.hidden = !day;
    if (!day) return;
    $.sky.replaceChildren(h('i', { 'aria-hidden': 'true' }, day === 'night' ? '☾' : '☀'), h('span', null, day === 'night' ? 'Night' : 'Day'));
    $.sky.title = day === 'night' ? 'It is night. It becomes day next turn if the player whose turn it is casts two or more spells during it.' : 'It is day. It becomes night next turn if the player whose turn it is casts no spells during it.';
  }

  /** Puts the painting behind the board once it is here, or takes it away. */
  function setScene() {
    const on = scene && sceneBox.checked, src = on ? `https://cards.scryfall.io/art_crop/front/${scene.art[0]}/${scene.art[1]}/${scene.art}.jpg` : '';
    if ($.scene.dataset.src === src) return;
    $.scene.dataset.src = src;
    $.scene.classList.remove('on');
    $.painter.hidden = true;
    if (!on) return;
    const img = new Image();
    img.onload = () => {
      if ($.scene.dataset.src !== src) return;
      $.scene.style.backgroundImage = `url("${src}")`;
      $.scene.classList.add('on');
      $.painter.hidden = false;
    };
    img.src = src;
  }

  /** Tells whose painting it is, and leads to more of theirs. */
  function credit() {
    const d = dialog(h('h2', null, `${scene.name}, painted by ${scene.by}`), h('p', null, `From ${scene.set}. © Wizards of the Coast.`),
      h('p', null, h('a', { href: scene.link, target: '_blank', rel: 'noopener noreferrer' }, scene.own ? `See ${scene.by}’s own page` : `See more lands by ${scene.by} on Scryfall`)),
      h('div.buttons', null, button('Close', () => d.close(), '.main')));
  }

  /** Lets a row scroll if its cards do not fit, keeping it where it was. */
  function fit(row, at = row.scrollLeft) {
    row.classList.remove('wide');
    const l = [...row.children], w = l.reduce((n, e) => n + e.offsetWidth + 8, 12);
    row.classList.toggle('wide', w > row.clientWidth);
    row.scrollLeft = at;
    fade(row);
  }
  /** Shows on which sides of a row there is more. */
  function fade(row) {
    row.classList.toggle('l', row.scrollLeft > 4);
    row.classList.toggle('r', row.scrollLeft + row.clientWidth < row.scrollWidth - 4);
  }
  const rowsOf = () => [$.me, ...theirs.values()].flatMap(r => [r.creatures, r.lands]);
  function scrolls(row) {
    if (row.scrolls) return;
    row.scrolls = true;
    row.addEventListener('scroll', () => { fade(row); hidePreview(); drawLines(); }, { passive: true });
    // A finger scrolls it too. The browser says so with a pointercancel; if it
    // does not, the row follows the finger from here.
    let drag = null;
    row.addEventListener('pointerdown', e => { drag = e.pointerType === 'touch' && e.isPrimary && row.matches('.wide') ? { x: e.clientX, at: row.scrollLeft } : null; });
    row.addEventListener('pointermove', e => {
      if (!drag || e.pointerType !== 'touch' || !e.isPrimary) return;
      const d = e.clientX - drag.x;
      if (drag.on ||= Math.abs(d) > 24) row.scrollLeft = drag.at - d;
    });
    row.addEventListener('pointercancel', () => { drag = null; });
    row.addEventListener('click', e => { if (drag?.on && e.detail) { e.preventDefault(); e.stopImmediatePropagation(); } drag = null; }, true);
    // A wheel that only goes up and down scrolls sideways here.
    row.addEventListener('wheel', e => { if (row.matches('.wide') && !e.deltaX && !e.ctrlKey) { e.preventDefault(); row.scrollLeft += e.deltaY; } }, { passive: false });
  }
  rowsOf().forEach(scrolls);

  const rank = n => { const e = n.dataset?.id != null ? n : n.lastElementChild; const f = face(defOf(view.state.cards[e.dataset.id])); return f?.types.includes('Land') ? 0 : 1; };

  function dress(id, e, c, v) {
    const now = v.now[id];
    e.classList.remove('going');
    e.classList.toggle('tapped', !!c.tap);
    e.classList.toggle('sick', !!now?.sick && c.zone === Z.FIELD);
    const attack = (v.state.attacks || []).find(a => a.card.i === id), atk = !!attack;
    e.classList.toggle('attacking', atk);
    e.classList.toggle('mine', c.ctl === me);
    const lead = (v.state.commanders || []).find(m => m.c === id);
    e.classList.toggle('leader', !!lead);
    e.setAttribute('aria-label', now?.name || face(defOf(c))?.name || 'Hidden card');
    e.querySelector('.badges')?.remove();
    e.querySelector('.from')?.remove();
    const away = e.parentElement === $.hand && c.zone !== Z.HAND;
    e.classList.toggle('away', away);
    if (away && WHERE[c.zone]) e.append(h('span.from', null, WHERE[c.zone]));
    if (lead?.casts && c.zone === Z.COMMAND) e.append(h('span.badges', null, h('i', null, `+${2 * lead.casts}`)));
    if (!now || c.zone !== Z.FIELD) return;
    const pt = e.querySelector('.pt');
    if (now.types?.includes('Creature')) {
      const p = pt || e.appendChild(h('span.pt'));
      p.textContent = `${now.p}/${now.t - (c.dmg || 0)}`;
      const base = (face(defOf(c))?.pt || '').split('/').map(Number);
      p.classList.toggle('hurt', !!c.dmg);
      p.classList.toggle('up', now.p > base[0] || now.t > base[1]);
    } else if (c.cnt?.LOYALTY || c.cnt?.DEFENSE) {
      (pt || e.appendChild(h('span.pt'))).textContent = c.cnt.LOYALTY || c.cnt.DEFENSE;
    } else pt?.remove();
    const b = Object.entries(c.cnt || {}).filter(([k]) => k !== 'LOYALTY' && k !== 'DEFENSE').map(([k, n]) => h('i', null, `${COUNTERS[k] || k.toLowerCase()}${n > 1 ? ' ×' + n : ''}`));
    if (attack && many()) b.push(h('i.at', null, '→ ' + (attack.at.k === 'p' && mine(attack.at.i) ? 'you' : refNameIn(attack.at, v))));
    if (b.length) e.append(h('span.badges', null, ...b));
  }

  /** Shows what matters in combat on the creatures that are in it, or could be. */
  function traits() {
    if (!view) return;
    const s = view.state, d = decision, on = new Set((s.attacks || []).flatMap(a => [a.card.i, ...(a.blk || []).map(b => b.i)]));
    if (d?.kind === 'attack' || d?.kind === 'block') d.options.forEach(o => o.ref?.k === 'c' && on.add(o.ref.i));
    if (d?.kind === 'attack') s.field.forEach(i => s.cards[i].ctl !== me && !s.cards[i].tap && view.now[i]?.types?.includes('Creature') && on.add(i)); // who could block them
    for (const [id, e] of els) {
      e.querySelector('.traits')?.remove();
      const l = on.has(id) ? TRAITS.filter(([k]) => view.now[id]?.kw?.includes(k) && !(k === 'First Strike' && view.now[id].kw.includes('Double Strike'))) : [];
      const n = face(defOf(s.cards[id]))?.name || 'Hidden card';
      e.setAttribute('aria-label', [n, ...l.map(([k]) => k.toLowerCase())].join(', '));
      if (l.length) e.append(h('span.traits' + (l.length > 3 ? '.two' : ''), null, ...l.map(trait)));
    }
  }

  // ---- events: what happened between two views

  const center = r => ({ x: r.left + r.width / 2, y: r.top + r.height / 2 });
  /** The opponent on whose board an element is. */
  const boardOf = e => { const b = e.closest('.foe'); return b ? foes.find(p => theirs.get(p).board === b) : null; };
  function whereIs(ref) {
    if (ref?.k === 'p') return visible(ref.i) ? sideOf(ref.i).bar : theirs.get(ref.i).chip;
    if (ref?.k === 'c') {
      const e = els.get(ref.i);
      if (!e?.isConnected) return null;
      const p = boardOf(e);
      return p == null || visible(p) ? e : theirs.get(p).chip; // what one cannot see happens at their name
    }
    return null;
  }

  async function play(events, v) {
    if (calm()) return;
    let budget = beat(3200); // however much happened, do not keep the player waiting
    const pause = async ms => { if (budget > 0) { budget -= beat(ms); await wait(beat(ms)); } };
    for (let i = 0; i < events.length; i++) {
      const e = events[i];
      if (e.m === 'Turn') {
        // What was done last, such as playing a land, is seen before the next turn begins.
        if (view && events.slice(0, i).some(x => x.m === 'ChangesZone')) {
          const { active, turn, phase } = view.state;
          layout({ ...v, decision: null, state: { ...v.state, active, turn, phase } });
          await pause(queue.length > 2 ? 250 : 650);
        }
        banner(mine(e.p) ? 'Your turn' : v.state.players[e.p].name + "'s turn");
        looked = -1;
        turnTo(e.p, true);
        await pause(500);
      } else if (e.m === 'SpellCast' && !mine(e.p)) {
        await announce(faceOf(v.state.cards[e.c.i]), pause);
      } else if (e.m === 'Ability' && !mine(e.p)) {
        // What a planeswalker does is as good as a spell. Of others it is enough to see who does it to whom.
        const lit = [e.c, ...(e.cs || [])].map(whereIs).filter(Boolean);
        lit.forEach(x => x.classList.add('struck'));
        if (e.text) await announce(faceOf(v.state.cards[e.c.i]), pause, e.text,
          [...new Set((e.cs || []).map(r => refNameIn(r, v)))].join(', ')); // which the card may lie over
        else await pause(350);
        lit.forEach(x => x.classList.remove('struck'));
      } else if (e.m === 'Attacks') {
        const a = whereIs(e.c);
        if (a?.matches('.chip')) continue;
        if (a?.classList.contains('going')) continue; // it stepped forward when it was chosen
        a?.animate({ translate: ['0 0', `0 ${e.p === me ? -14 : 14}px`] }, { duration: beat(160), fill: 'forwards', composite: 'add' }).finished.then(x => { setTimeout(() => x.cancel(), beat(500)); });
        await pause(90);
      } else if (e.m === 'DamageDone') {
        // Damage dealt at the same moment is shown at the same moment.
        const all = [e], gains = [];
        while (events[i + 1] && ['DamageDone', 'LifeLost', 'LifeGained'].includes(events[i + 1].m) && (events[i + 1].m !== 'DamageDone' || events[i + 1].cb === e.cb)) {
          i++;
          if (events[i].m === 'DamageDone') all.push(events[i]);
          if (events[i].m === 'LifeGained') gains.push(events[i]);
        }
        for (const d of all) hit(d);
        await pause(430);
        for (const g of gains) float(whereIs({ k: 'p', i: g.p }), '+' + g.n, 'gain');
        if (gains.length) await pause(300);
      } else if (e.m === 'LifeGained') {
        float(whereIs({ k: 'p', i: e.p }), '+' + e.n, 'gain');
        await pause(150);
      } else if (e.m === 'LifeLost' && events[i + 1]?.m !== 'DamageDone') {
        float(whereIs({ k: 'p', i: e.p }), '−' + e.n, 'loss');
        await pause(150);
      } else if (e.m === 'Reveal' && !mine(e.p)) {
        for (const [i, def] of (e.defs || []).slice(0, 4).entries()) {
          const c = v.state.cards[e.cards?.[i]?.i]; // which may be another card by now
          await announce(printed(face(def), c?.def === def ? c.art : ''), pause);
        }
      } else if (e.m === 'Day') {
        if (events.slice(0, i).some(x => x.m === 'Turn')) await pause(450); // whose turn it is can be read first
        drawSky(e.text);
        if (!calm()) $.sky.animate({ scale: [1, 1.5, 1] }, { duration: beat(600), easing: 'ease-out' });
        banner(e.text === 'night' ? '☾ Night falls' : '☀ It is day');
        await pause(700);
      } else if (e.m === 'BecomeMonarch') {
        drawCrown(e.p + 1);
        if (!calm()) whereIs({ k: 'p', i: e.p })?.querySelector('.crown:not([hidden])')?.animate({ translate: ['0 -34px', '0 0'], scale: [2.4, 1], opacity: [0, 1] }, { duration: beat(600), easing: 'cubic-bezier(.3,1.5,.5,1)' });
        banner(mine(e.p) ? '♛ You are the monarch' : `♛ ${v.state.players[e.p].name} is the monarch`);
        await pause(800);
      } else if (e.m === 'Left') {
        banner(e.text);
        await pause(700);
      } else if (e.m === 'Countered') {
        toast(`${e.text} was countered`);
      } else if (e.m === 'Regenerated') {
        whereIs(e.c)?.animate({ filter: ['none', 'hue-rotate(90deg) brightness(1.8)', 'none'] }, beat(400));
      }
    }
  }

  function hit(d) {
    const from = whereIs(d.src), to = whereIs(d.tg);
    if (!to) return;
    const b = center(to.getBoundingClientRect());
    if (from && d.cb && !from.matches('.chip')) {
      const a = center(from.getBoundingClientRect());
      from.animate({ translate: ['0 0', `${(b.x - a.x) * 0.55}px ${(b.y - a.y) * 0.55}px`, '0 0'], zIndex: [6, 6, 6], offset: [0, 0.4, 1] }, { duration: beat(400), easing: 'cubic-bezier(.5,0,.3,1)' });
    } else if (from) {
      const a = center(from.getBoundingClientRect());
      const bolt = h('div.bolt');
      bolt.style.left = a.x + 'px'; bolt.style.top = a.y + 'px';
      document.body.append(bolt);
      bolt.animate({ translate: ['0 0', `${b.x - a.x}px ${b.y - a.y}px`] }, { duration: beat(260), easing: 'ease-in' }).finished.finally(() => bolt.remove());
    }
    const delay = beat(d.cb ? 150 : 240);
    to.animate({ translate: ['0 0', '-5px 0', '5px 0', '-3px 0', '0 0'], filter: ['none', 'brightness(2.2) saturate(0)', 'none'] }, { duration: beat(240), delay });
    setTimeout(() => float(to, '−' + d.n, 'loss'), delay);
  }

  function float(at, text, cls) {
    const c = center(at.getBoundingClientRect());
    const f = h('div.float.' + cls, null, text);
    f.style.left = c.x + 'px'; f.style.top = c.y + 'px';
    document.body.append(f);
    f.animate({ translate: ['-50% -50%', '-50% -190%'], opacity: [1, 1, 0], scale: [0.7, 1.15, 1] }, { duration: beat(850), easing: 'ease-out' }).finished.finally(() => f.remove());
  }

  function banner(text) {
    const b = h('div.banner', null, text);
    $.table.append(b);
    b.animate({ opacity: [0, 1, 1, 0], translate: ['-40px 0', '0 0', '0 0', '40px 0'], offset: [0, 0.2, 0.75, 1] }, { duration: beat(950) }).finished.finally(() => b.remove());
  }

  /** Shows a card in the middle of the table for a moment, with what it does if that is not all it says. */
  async function announce(f, pause, text, at) {
    if (!f) return;
    const c = h('div');
    drawCard(c, f);
    c.classList.add('announce');
    $.table.append(c);
    c.animate({ opacity: [0, 1], scale: [0.6, 1], translate: ['0 -120px', '0 0'] }, { duration: beat(200), easing: 'ease-out' });
    if (text) c.append(h('p.does', null, ...symbols(text), at && h('b', null, '→ ' + at)));
    let held = false; // it stays for as long as it is
    previewOn(c, () => f);
    const lift = () => { held = false; };
    c.addEventListener('pointerdown', () => { held = true; });
    addEventListener('pointerup', lift);
    addEventListener('pointercancel', lift);
    await pause(text ? 1500 : 620);
    while (held && !closed) await wait(50);
    removeEventListener('pointerup', lift);
    removeEventListener('pointercancel', lift);
    hidePreview();
    c.style.pointerEvents = 'none';
    c.animate({ opacity: [1, 0], scale: [1, 0.8] }, { duration: beat(140), fill: 'forwards' }).finished.finally(() => c.remove());
  }

  function log(events, v) {
    const known = new Map(); // the cards that this is about, by name
    for (const e of events) {
      for (const r of [e.c, e.src, e.tg, ...(e.cs || []), ...(e.aims || []), ...(e.cards || [])]) {
        const f = r?.k === 'c' && faceOf(v.state.cards[r.i]);
        if (f) known.set(f.name, f);
      }
      for (const d of e.defs || []) if (face(d) && !known.has(face(d).name)) known.set(face(d).name, face(d));
    }
    const names = [...known.keys()].filter(Boolean).sort((a, b) => b.length - a.length);
    const find = names.length && new RegExp('(' + names.map(n => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|') + ')');
    const cardName = n => { const e = h('span.name', null, n); previewOn(e, () => known.get(n)); return e; };
    $.log.append(...lines(events, v).map(({ text, turn }) => h(turn ? 'li.turn' : 'li', null, ...(find && !turn ? text.split(find).filter(Boolean).map(t => known.has(t) ? cardName(t) : t) : [text]))));
    while ($.log.children.length > 200) $.log.firstChild.remove();
    $.log.scrollTop = $.log.scrollHeight;
  }

  function refNameIn(r, v) {
    if (r.k === 'p') return v.state.players[r.i].name;
    if (r.k === 's') return v.state.stack?.find(i => i.id === r.i)?.text || 'a spell';
    return face(defOf(v.state.cards[r.i]))?.name || 'a card';
  }

  // ---- asking

  const button = (text, f, cls = '') => h('button' + cls, { type: 'button', onclick: f }, ...symbols(text));

  function ask() {
    question();
    traits();
    hints();
    place();
    drawLines(); // which end elsewhere if the cards have moved
  }

  const narrow = matchMedia('(max-width: 760px)');

  /** Puts the question where the eyes are: on the table, unless it is only about going on. On a phone, it is always below the hand. */
  function place() {
    const here = !!decision && decision.kind !== 'priority' && !narrow.matches;
    if (here !== $.strip.contains($.prompt)) {
      if (here) $.strip.append($.prompt, $.buttons);
      else { $.ask.prepend($.prompt); $.ask.append($.buttons); }
    }
    $.strip.hidden = !here;
    $.elsewhere.hidden = !here;
    $.middle.classList.toggle('asking', here);
    // More than fits in a line lies over the table instead of pushing the cards aside.
    $.strip.classList.toggle('tall', here && ($.prompt.textContent + $.buttons.textContent).length - (decision.text?.length || 0) > 110);
  }

  /** Marks the names of opponents out of sight who have something that can be chosen. */
  function hints() {
    if (!many()) return;
    for (const p of foes) {
      const r = theirs.get(p), can = !visible(p) && [r.bar, ...r.board.querySelectorAll('.can')].find(e => e.classList.contains('can'));
      r.chip.classList.toggle('can', !!can);
      r.chip.classList.toggle('harm', !!can && (can === r.bar || can.classList.contains('harm')));
      r.chip.setAttribute('aria-pressed', p === inFront());
    }
  }

  /** What the ability that asks says, for a question that does not say so itself. All of it shows at a tap, and its card when held. */
  function reason(d) {
    if (!d.text) return [];
    const e = h('small.reason', { title: d.text, onclick: () => { e.classList.toggle('open'); drawLines(); } }, ...symbols(d.text));
    previewOn(e, () => faceOf(view?.state.cards[d.src?.i]));
    return [e];
  }

  function question() {
    const d = decision;
    if (d) els.forEach(e => e.classList.remove('going')); // without a question they wait for what the server says
    els.forEach(e => e.classList.remove('asker'));
    $.table.classList.remove('choosing');
    els.forEach(e => e.classList.remove('can', 'picked', 'harm', 'tap', 'use', 'waits'));
    if (d) $.table.querySelectorAll('.aim').forEach(e => e.remove());
    [$.me, ...theirs.values()].forEach(r => r.bar.classList.remove('can', 'picked'));
    document.querySelectorAll('.stack .can').forEach(e => e.classList.remove('can', 'picked'));
    if (reel) { controls(); return; }
    $.buttons.replaceChildren();
    if (!d) {
      const who = view?.state.players[view.waiting]?.name;
      if (view && !view.state.over && claimAt != null && view.waiting !== me) {
        const min = Math.ceil((claimAt - performance.now()) / 60000), win = foes.length === 1, what = win ? 'claim the win' : 'go on without them';
        $.prompt.textContent = min > 0 ? `${who} is not connected. You can ${what} in ${min} minute${min > 1 ? 's' : ''}.` : `${who} has not come back. You can keep waiting, or ${what}.`;
        if (min <= 0) $.buttons.append(button(win ? 'Claim the win' : `Go on without ${who}`, () => send({ t: 'claim', seat: me })));
      } else if (view && !view.state.over && waits && view.waiting !== me) $.prompt.textContent = `${who} is away. The game is saved, so you can leave too and come back from the home page.`;
      else if (view && !view.state.over) $.prompt.textContent = view.waiting === me ? '' : (isOut(me) ? 'You are out of the game. ' : '') + `${who} is thinking…`;
      if (watch) {
        if (!view || view.state.over) return;
        $.prompt.replaceChildren(`${who} is thinking…`, ...(view.asked && view.asked.kind !== 'priority' ? [h('small.reason', null, ...symbols(view.asked.prompt))] : []));
        $.buttons.append(button('Leave', onLeave));
      } else if (view && !view.state.over && isOut(me)) $.buttons.append(button('Leave', onLeave));
      else if (view && !view.state.over && pace === 'long' && view.waiting !== me) $.buttons.append(button('Leave for now', pause, '.leave'));
      return;
    }
    $.prompt.replaceChildren(...symbols(d.prompt), ...reason(d));
    if (d.kind === 'mulligan') {
      $.buttons.append(button('Keep', () => answer({ picks: [0] }), '.main'), button(d.options[1].label, () => answer({ picks: [1] })));
      return;
    }
    if (d.kind === 'block') {
      const n = group.length, foe = new Set(group.flatMap(id => blocks(id)));
      d.options.forEach(o => mark(o.ref, pairs.some(p => p[0] === o.ref.i) || group.includes(o.ref.i)));
      group.forEach(id => els.get(id)?.classList.add('waits'));
      $.table.classList.toggle('choosing', n > 0);
      foe.forEach(i => els.get(i)?.classList.add('can', 'harm'));
      const few = (d.need || []).map(([a, lo]) => [a, lo, pairs.filter(p => p[1] === a).length]).filter(([, lo, k]) => k && k < lo);
      few.forEach(([a, lo]) => els.get(a)?.append(h('span.aim', null, `needs ${lo}`)));
      $.prompt.textContent = n ? `${creatures(n)}: ${tap()} the attacker ${n > 1 ? 'they block' : 'it blocks'}`
        : few.length ? `${nameOf(few[0][0])} can only be blocked by ${few[0][1]} or more creatures`
        : `${tap(true)} creatures, then the attacker they should block`;
      $.buttons.append(button(pairs.length ? `Block with ${new Set(pairs.map(p => p[0])).size}` : 'No blocks', () => answer({ pairs }), '.main'));
      return;
    }
    if (d.kind === 'attack') {
      const going = d.options.filter(goes), n = group.length, wide = several();
      d.options.forEach(o => mark(o.ref, goes(o)));
      going.forEach(o => {
        const e = els.get(o.ref.i), waits = group.includes(o.ref.i);
        e?.classList.add('going');
        if (!wide) return;
        e?.classList.toggle('waits', waits);
        e?.append(h('span.aim' + (waits ? '.open' : ''), null, '→ ' + refNameIn(aimOf(o), view)));
      });
      if (wide) {
        if (n) targets(group).forEach(r => mark(r, false, true));
        const at = [...new Set(group.map(id => refNameIn(aimOf(optionOf(id)), view)))];
        $.prompt.textContent = n ? `${creatures(n)}: ${tap()} who ${n > 1 ? 'they attack' : 'it attacks'}, or confirm${at.length === 1 ? ' to attack ' + at[0] : ''}`
          : going.length ? `${tap(true)} more creatures, or confirm` : `${tap(true)} creatures, then who they attack`;
      }
      $.buttons.append(button(going.length ? `Attack with ${going.length}` : 'No attack', () => answer({ picks: going.map(o => d.options.indexOf(o)), ...(wide && going.length ? { at: going.map(aimOf) } : {}) }), '.main'));
      const rest = d.options.filter(o => !group.includes(o.ref.i) && !aims.has(o.ref.i));
      if (rest.some(o => !goes(o))) $.buttons.append(button('Select all', () => { group = [...group, ...rest.map(o => o.ref.i)]; ask(); }));
      return;
    }
    if (d.kind === 'priority') {
      d.options.forEach(o => o.ref && (byHand(o) ? els.get(o.ref.i)?.classList.add('tap') : mark(o.ref)));
      // Using a permanent looks different from attacking with it.
      d.options.forEach(o => { if ((o.act === 'ability' || o.act === 'mana') && !byHand(o) && view.state.cards[o.ref?.i]?.zone === Z.FIELD) els.get(o.ref.i)?.classList.add('use'); });
      const s = view.state;
      // What can be played from somewhere that is not in sight.
      d.options.forEach((o, i) => {
        const c = o.ref?.k === 'c' && s.cards[o.ref.i];
        if (c && !byHand(o) && !shown(o.ref.i)) $.buttons.append(button(`${o.label}${WHERE[c.zone] ? ' (from ' + WHERE[c.zone] + ')' : ''}`, () => answer({ picks: [i] })));
      });
      const responding = s.stack?.length;
      const next = responding ? 'Let it resolve' : s.active !== me ? 'Pass' : s.phase === 3 ? 'To combat' : s.phase === 10 ? 'End turn' : 'Continue';
      $.buttons.append(button(next, () => answer({ picks: [0] }), '.main'));
      if (s.active === me && !responding && s.phase < 10) $.buttons.append(button('End turn', () => { yieldTurn = s.turn; answer({ picks: [0] }); }));
      return;
    }
    // every kind of "choose"
    const same = new Set(d.options.map(o => o.ref && o.ref.k + o.ref.i)).size < d.options.length; // such as how much of the damage one target gets
    const onTable = !same && d.options.every(o => o.ref && (o.ref.k !== 'c' || shown(o.ref.i)));
    if (d.why === 'order') {
      if (onTable) d.options.forEach((o, i) => o.ref && mark(o.ref, picked.includes(i)));
      d.options.forEach((o, i) => $.buttons.append(button((picked.includes(i) ? picked.indexOf(i) + 1 + '. ' : '') + o.label, () => pick(i), (picked.includes(i) ? '.main' : '') + (o.ref ? '' : '.rank'))));
      // Those not picked follow as they are listed.
      $.buttons.append(button(picked.length ? 'Done' : 'Keep this order', () => answer({ picks: [...picked, ...d.options.map((_, i) => i).filter(i => !picked.includes(i))] }), '.main'));
    } else if (onTable && d.options.length) {
      d.options.forEach((o, i) => mark(o.ref, picked.includes(i), d.harm && d.why === 'target'));
      $.table.classList.add('choosing');
      if (d.src?.k === 'c') els.get(d.src.i)?.classList.add('asker');
      if (d.min !== 1 || d.max !== 1) {
        const ok = picked.length >= d.min;
        const b = button(picked.length ? `Confirm ${picked.length}` : d.min ? `Choose ${d.min}` : 'Choose none', () => answer({ picks: picked }), '.main');
        b.disabled = !ok;
        $.buttons.append(b);
      }
    } else if (!same && d.options.every(o => o.ref?.k === 'c')) {
      $.buttons.append(button('Choose cards…', picker, '.main'));
      picker();
    } else if (d.any || d.options.length > 24 && d.max === 1) {
      longList(d);
    } else {
      $.buttons.append(...among(d.options.map((o, i) => button(o.label, () => pick(i), picked.includes(i) ? '.main' : '')), d.cant));
      if (d.max > 1 || d.min === 0) {
        const b = button(picked.length ? 'Confirm' : 'None', () => answer({ picks: picked }), '.main');
        b.disabled = picked.length < d.min;
        $.buttons.append(b);
      }
    }
    if (d.cancel) $.buttons.append(button('Take back', () => answer({ cancel: true }), '.quiet'));
  }

  /** Whether an option is tapping for mana, which paying does by itself. */
  const byHand = o => o.how === 'tap' || o.how === 'use' || o.act === 'untap';

  /** Whether a card can be clicked where it is. */
  const shown = id => {
    const c = view.state.cards[id];
    const e = els.get(id);
    return e?.isConnected && (c.zone !== Z.GRAVE || e.parentElement === $.hand) && !!defOf(c);
  };

  /** Buttons for what can be chosen, and grey ones between them for what cannot, saying why. */
  function among(can, cant) {
    const all = [...can];
    for (const x of (cant || []).toSorted((a, b) => a.at - b.at)) {
      const b = button(x.label, () => {}, '.cant');
      b.disabled = true;
      if (x.why) b.append(h('small', null, x.why));
      all.splice(x.at, 0, b);
    }
    return all;
  }

  /** A choice among many names or numbers, narrowed down by typing. If any card can be named, typing finds the others too. */
  function longList(d) {
    const box = h('input', { type: 'search', placeholder: d.any ? 'Type the name of any card' : 'Type to search', 'aria-label': d.prompt });
    let more = [], timer, asked = 0;
    const look = () => {
      const q = box.value.replace(/["\\]/g, ' ').trim(), n = ++asked;
      clearTimeout(timer);
      more = [];
      if (d.any && q.length > 1) timer = setTimeout(async () => {
        const r = await api('cards', { q: `"${q}" ${d.among || ''}`, format: 'sixty' }).catch(e => { toast(e.message); return { cards: [] }; });
        if (n !== asked) return;
        const have = new Set(d.options.map(o => o.label));
        more = r.cards.map(c => c.name).filter(c => !have.has(c));
        draw();
      }, 250);
    };
    const list = h('div.buttons.tall.long');
    const draw = () => {
      const q = box.value.toLowerCase();
      const hits = d.options.map((o, i) => [o.label, i]).filter(([l]) => l.toLowerCase().includes(q));
      hits.sort((a, b) => b[0].toLowerCase().startsWith(q) - a[0].toLowerCase().startsWith(q));
      const all = hits.slice(0, 40).map(([l, i]) => button(l, () => answer({ picks: [i] })));
      const first = l => l.toLowerCase().startsWith(q) ? 0 : 1;
      all.push(...more.toSorted((a, b) => first(a) - first(b)).slice(0, 40).map(l => button(l, () => answer({ name: l }))));
      list.replaceChildren(...all);
    };
    box.oninput = () => { look(); draw(); };
    draw();
    $.buttons.append(box, list);
  }

  function mark(ref, on, harm) {
    const e = ref.k === 'c' ? els.get(ref.i) : ref.k === 'p' ? sideOf(ref.i).bar : $.stack.querySelector(`[data-stack="${ref.i}"]`);
    e?.classList.add('can');
    e?.classList.toggle('picked', !!on);
    e?.classList.toggle('harm', !!harm);
  }

  // ---- attacking and blocking: creatures are tapped into a group, which then goes at what is tapped

  const tap = start => { const t = matchMedia('(pointer: coarse)').matches ? 'tap' : 'click'; return start ? t[0].toUpperCase() + t.slice(1) : t; };
  const creatures = n => n > 1 ? `${n} creatures` : '1 creature';
  const nameOf = id => view.now[id]?.name || face(defOf(view.state.cards[id]))?.name || 'It';
  const sameRef = (a, b) => a.k === b.k && a.i === b.i;
  const optionOf = id => decision.options.find(o => o.ref?.i === id);
  /** Everything that any of these creatures can attack. */
  const targets = ids => ids.flatMap(id => optionOf(id).at || []).filter((r, i, l) => l.findIndex(x => sameRef(x, r)) === i);
  const several = () => targets(decision.options.map(o => o.ref.i)).length > 1;
  const goes = o => o.n === 1 || group.includes(o.ref.i) || aims.has(o.ref.i);
  /** What an attacker attacks: what it was sent at, or else the opponent in front. */
  const aimOf = o => aims.get(o.ref.i) || o.at.find(r => r.k === 'p' && r.i === inFront()) || o.at[0];
  /** The attackers that a creature can still be told to block. */
  const blocks = id => optionOf(id).can.filter(a => !pairs.some(p => p[0] === id && p[1] === a));

  /** Takes a creature into the group. What it was told before is forgotten when it is taken out again. */
  function join(id, had) {
    if (group.includes(id)) { group = group.filter(x => x !== id); pairs = pairs.filter(p => p[0] !== id); }
    else if (had) pairs = pairs.filter(p => p[0] !== id);
    else { group = [...group, id]; aims.delete(id); }
    ask();
  }

  /** Has those of the group go who can, and says who cannot. */
  function sendOff(can, what) {
    const go = group.filter(can), rest = group.filter(id => !can(id));
    group = rest;
    if (rest.length) toast(`${rest.map(nameOf).join(' and ')} can’t ${what}`);
    return go;
  }

  /** Sends the group at a player, planeswalker or battle. */
  function sendAt(ref) {
    if (decision?.kind !== 'attack' || !group.length || !several()) return;
    const to = id => optionOf(id).at.find(r => sameRef(r, ref));
    sendOff(to, 'attack ' + refNameIn(ref, view)).forEach(id => aims.set(id, to(id)));
    ask();
  }

  function pick(i) {
    const d = decision;
    if (d.min === 1 && d.max === 1) { answer({ picks: [i] }); return; }
    if (picked.includes(i)) picked = picked.filter(x => x !== i);
    else if (picked.length < d.max) picked = [...picked, i];
    if (d.why === 'order' && !d.options[i].ref && picked.length === d.max - 1) { // abilities, and only one is left
      answer({ picks: [...picked, ...d.options.map((_, i) => i).filter(i => !picked.includes(i))] });
      return;
    }
    ask();
  }

  // Cards that are not on the table, such as when searching a library.
  let open = null;
  function picker() {
    open?.close();
    const d = decision;
    const sel = new Set();
    const go = button('Choose none', () => { open.close(); answer({ picks: [...sel] }); }, '.main');
    const update = () => { go.textContent = sel.size ? `Choose ${sel.size}` : d.min ? `Choose ${d.min}` : 'Choose none'; go.disabled = sel.size < d.min; };
    const cards = d.options.map((o, i) => {
      const b = cardButton(faceOf(view.state.cards[o.ref.i]), { onclick: () => {
        if (sel.has(i)) sel.delete(i); else { if (sel.size >= d.max) { if (d.max !== 1) return; sel.clear(); cards.forEach(c => c.classList.remove('picked')); } sel.add(i); }
        b.classList.toggle('picked', sel.has(i));
        update();
      } });
      return b;
    });
    update();
    open = dialog(h('h2', null, d.prompt), h('div.grid', null, ...cards), h('div.buttons', null, go, d.cancel ? button('Take back', () => { open.close(); answer({ cancel: true }); }, '.quiet') : null));
  }

  /** The cards in a library that you have seen and could still keep track of, and how far down they are. */
  const known = p => view.state.players[p].lib.toReversed().map((id, i) => [id, i + 1]).filter(([id]) => defOf(view.state.cards[id]));

  function showKnown(p) {
    const l = known(p), n = view.state.players[p].lib.length;
    if (!l.length) return;
    const where = i => i === 1 ? 'Top card' : i === n ? 'Bottom card' : i <= n / 2 ? `${i} from the top` : `${n - i + 1} from the bottom`;
    const d = dialog(h('h2', null, `${view.state.players[p].name}'s library`), h('p.muted', null, 'Cards you have seen, until it is shuffled.'),
      h('div.grid', null, ...l.map(([id, i]) => h('div.ware', null, cardButton(faceOf(view.state.cards[id]), {}), h('small', null, where(i))))),
      h('div.buttons', null, button('Close', () => d.close(), '.main')));
  }

  function showPile(p) {
    const pl = view.state.players[p];
    const sorts = ids => SORTS.map(([t, many]) => [t, many, ids.filter(id => face(defOf(view.state.cards[id]))?.types.split(' ').includes(t)).length]).filter(x => x[2]).map(([t, many, n]) => `${n} ${n > 1 ? many : t.toLowerCase()}`).join(', ');
    const list = (t, ids) => ids.length ? [h('h3', null, `${t}, ${ids.length} card${ids.length > 1 ? 's' : ''}`), h('p.muted', null, sorts(ids)), h('div.grid', null, ...ids.toReversed().map(id => cardButton(faceOf(view.state.cards[id]), { onclick: () => {
      if (decision?.kind === 'priority' && decision.options.some(o => o.ref?.i === id)) { d.close(); menu?.close(); clickCard(id); }
    } })))] : [];
    const d = dialog(h('h2', null, pl.name), ...(pl.grave.length + pl.exile.length ? [...list('Graveyard', pl.grave), ...list('Exile', pl.exile)] : [h('p', null, 'Nothing here yet.')]),
      h('div.buttons', null, button('Close', () => d.close(), '.main')));
  }

  function clickCard(id) {
    const d = decision;
    const c = view?.state.cards[id];
    if (!c) return;
    if (d?.kind === 'block') {
      const o = optionOf(id);
      if (o) join(id, pairs.filter(p => p[0] === id).length >= Math.min(o.n || 1, o.can.length));
      else if (group.length && (view.state.attacks || []).some(a => a.card.i === id)) {
        pairs = [...pairs, ...sendOff(x => blocks(x).includes(id), 'block ' + nameOf(id)).map(x => [x, id])];
        ask();
      }
      return;
    }
    if (d?.kind === 'attack') {
      if (optionOf(id)) { join(id); return; }
      if (group.length && c.zone === Z.FIELD && several() && targets(d.options.map(o => o.ref.i)).some(r => r.k === 'c' && r.i === id)) { sendAt({ k: 'c', i: id }); return; }
    }
    const opts = (d?.options || []).map((o, i) => [o, i]).filter(([o]) => o.ref?.k === 'c' && o.ref.i === id);
    if (!opts.length) {
      if (c.zone === Z.GRAVE) showPile(c.own);
      return;
    }
    // What a card can do beside this is shown if there would be no way back, or a creature would be lost.
    const cant = view.beside?.[id];
    const costs = o => o.how === 'use' || o.act === 'mana' && !o.how; // more than a tap
    if (opts.length === 1 && !costs(opts[0][0]) && !cant) { pick(opts[0][1]); return; }
    const m = dialog(h('h2', null, face(defOf(c)).name), h('div.buttons.tall', null, ...among(opts.map(([o, i]) => button(o.label, () => { m.close(); pick(i); })), cant), button('Never mind', () => m.close(), '.quiet')));
  }
  function clickPlayer(p) {
    if (decision?.kind === 'attack') { sendAt({ k: 'p', i: p }); return; }
    const i = decision?.options.findIndex(o => o.ref?.k === 'p' && o.ref.i === p) ?? -1;
    if (i >= 0) pick(i);
  }
  function clickStack(id) {
    const i = decision?.options.findIndex(o => o.ref?.k === 's' && o.ref.i === id) ?? -1;
    if (i >= 0) { pick(i); return; }
    lit = id;
    const p = elsewhere(view.state.stack.find(x => x.id === id));
    if (p != null) { looked = view.state.turn; look.look(foes.indexOf(p)); }
    drawLines();
  }

  /** The targets of something on the stack, each once. */
  const aimedAt = item => (item?.parts || []).flatMap(p => p.tg || []).filter((r, i, l) => l.findIndex(x => x.k === r.k && x.i === r.i) === i);
  /** An opponent out of sight who is a target of it, or has one. */
  const elsewhere = item => aimedAt(item).map(r => r.k === 'p' ? r.i : r.k === 'c' && view.state.cards[r.i].zone === Z.FIELD ? view.state.cards[r.i].ctl : null).find(p => p != null && theirs.has(p) && !visible(p));
  /** Where a target is to be seen, unless it has gone. */
  function targetAt(r) {
    if (r.k === 's') return $.stack.querySelector(`[data-stack="${r.i}"]`);
    if (r.k === 'p') return whereIs(r);
    const c = view.state.cards[r.i];
    if ((c.z || 0) !== (r.z || 0)) return null;
    return c.zone === Z.GRAVE && !els.get(r.i)?.isConnected ? sideOf(c.own).grave : whereIs(r);
  }

  /** Marks the targets of one item of the stack, and returns lines to them. */
  function aimLines() {
    const stack = view.state.stack || [], item = stack.find(i => i.id === lit) || stack.at(-1);
    root.querySelectorAll('.aimed').forEach(e => e.classList.remove('aimed'));
    $.stack.querySelectorAll('.item').forEach(e => {
      const i = stack.find(x => String(x.id) === e.dataset.stack);
      e.classList.toggle('shown', stack.length > 1 && i === item);
      const hint = i && e.querySelector('small');
      if (hint) hint.hidden = elsewhere(i) == null;
    });
    if (!item || look.moving()) return [];
    const from = $.stack.querySelector(`[data-stack="${item.id}"]`);
    return aimedAt(item).map(targetAt).filter(e => e?.isConnected).map(e => { e.classList.add('aimed'); return $.table.contains(e) && [from, e]; }).filter(Boolean);
  }

  function drawLines() {
    if (!view) return;
    const box = $.table.getBoundingClientRect();
    const all = [...pairs, ...(view.state.attacks || []).flatMap(a => (a.blk || []).map(b => [b.i, a.card.i]))];
    const ends = all.map(([b, a]) => [els.get(b), els.get(a)]);
    $.lines.replaceChildren(...[...ends, ...aimLines().map(l => [...l, 'aims'])].map(([x, y, cls]) => {
      if (!x?.isConnected || !y?.isConnected || look.moving() || [x, y].some(e => { const p = boardOf(e); return p != null && !visible(p); })) return null;
      const p = center(x.getBoundingClientRect()), q = center(y.getBoundingClientRect());
      const l = document.createElementNS('http://www.w3.org/2000/svg', 'line');
      if (cls) l.setAttribute('class', cls);
      for (const [k, n] of Object.entries({ x1: p.x - box.left, y1: p.y - box.top, x2: q.x - box.left, y2: q.y - box.top })) l.setAttribute(k, n);
      return l;
    }).filter(Boolean));
  }

  /** Tells somebody that the others play on without them. */
  function isOver() {
    const why = (view.state.events || []).findLast(e => e.m === 'Left' && e.p === me)?.text;
    const d = dialog(h('h2', null, 'You are out'), h('p', null, `${why ? why + '. ' : ''}The others play on.`),
      h('div.buttons', null, button('Watch', () => d.close(), '.main'), button('Leave', () => { d.close(); onLeave(); }, '.quiet')));
  }

  let ended = false;
  function finish(v) {
    ask();
    $.prompt.textContent = 'The duel is over';
    $.buttons.replaceChildren(button('Leave', onLeave, '.main'));
    if (ended) return;
    ended = true;
    const won = v.state.winner === me;
    const d = dialog(h('h2', null, v.state.winner < 0 ? 'A draw' : watch ? `${v.state.players[v.state.winner].name} wins` : won ? 'Victory' : 'Defeat'), !watch && many() && !won && v.state.winner >= 0 && h('p', null, `${v.state.players[v.state.winner].name} wins.`), h('p', null, (v.state.events || []).findLast(e => e.m === 'GameOver')?.text || ''),
      h('div.buttons', null, button('Continue', () => { d.close(); onLeave(); }, '.main'), taped && onReplay && button('Watch the replay', () => { d.close(); onReplay(); }), button('Look at the table', () => d.close(), '.quiet')));
  }

  const keys = e => {
    if (e.target.closest?.('dialog, input, textarea') || document.querySelector('dialog[open]')) return;
    if (e.key === ' ' && !e.repeat) {
      e.preventDefault(); // or the focused card would be clicked as well
      if (!reel || !e.target.closest?.('button:not(.card)')) $.buttons.querySelector('.main:not(:disabled)')?.click();
    } else if (reel && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
      step(e.key === 'ArrowLeft' ? (e.shiftKey ? lastTurn : lastStep) : e.shiftKey ? nextTurn : nextStep);
    } else if ((e.key === 'ArrowLeft' || e.key === 'ArrowRight') && many()) {
      looked = view.state.turn;
      look.turn(e.key === 'ArrowLeft' ? -1 : 1);
    } else if (e.key === 'Escape' && decision?.cancel) answer({ cancel: true });
  };
  addEventListener('keydown', keys);
  const resized = () => { place(); rowsOf().forEach(r => fit(r)); drawLines(); };
  addEventListener('resize', resized);
  connect();
  return () => {
    closed = true;
    clearTimeout(claimTimer);
    clearTimeout(deaf);
    clearTimeout(again);
    clearInterval(pulse);
    document.removeEventListener('visibilitychange', check);
    removeEventListener('online', check);
    removeEventListener('keydown', keys);
    removeEventListener('resize', resized);
    look.stop(); ws.close(); worker?.terminate(); open?.close(); menu?.close(); hidePreview();
  };
}
