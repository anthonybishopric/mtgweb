// Drafts and sealed events: choosing a set, picking, building, and the matches.
import { h, api, btn, guard, toast, setting, setSetting } from './util.js';
import { playFriend } from './friend.js';
import { fetchFaces, face, printed, cardButton, pip } from './cards.js';
import { deckEditor, line, curve, count } from './decks.js';
import { go, leave, back, rename, here, render } from './router.js';
import { avatar, dress } from './avatar.js';
import { quitEvent, withQuit } from './quit.js';

// The drafting AI runs in a worker, in this browser. It is the same code that
// picks for the other seats on the server.
let worker = null, asked = 0;
const waiting = new Map();
function think(op, data) {
  if (!worker) {
    worker = new Worker('/js/ai-worker.js');
    worker.onmessage = ({ data: m }) => {
      const [ok, no] = waiting.get(m.id) || [];
      waiting.delete(m.id);
      if (m.fatal) { waiting.forEach(([, n]) => n(new Error(m.error))); waiting.clear(); worker = null; } else if (m.error) no?.(new Error(m.error)); else ok?.(m.result);
    };
  }
  const id = ++asked;
  worker.postMessage({ op, id, data });
  return new Promise((ok, no) => waiting.set(id, [ok, no]));
}
const known = (e, l) => l.map(p => e.cards[p.s + '|' + p.n]);

const STAGE = { draft: e => `picking, ${e.picks} cards so far`, build: () => 'building a deck', play: e => `${e.won} won, ${e.lost} lost`, over: e => `finished, ${e.won} won and ${e.lost} lost` };
const KINDS = { draft: ['Booster draft', 'Three packs, eight at the table'], sealed: ['Sealed', 'Six packs, all yours'], commander: ['Commander cube', 'Draft a cube two cards at a time, then play with a commander and 40 life'] };
// The lobby one came from, or the one for this kind of event.
const toLobby = e => leave(KINDS[here().from?.slice(1)] ? here().from : '/' + e.kind);
const leadNames = l => (l || []).map(x => x.name).join(' and ');

// The share of the games with a winner that were won, or nothing before the first.
const rate = ([won, lost]) => won + lost ? Math.round(100 * won / (won + lost)) + '%' : '';
const RATE = 'Games won, of those that somebody won';
const nth = n => n + (n % 100 > 10 && n % 100 < 14 ? 'th' : ['th', 'st', 'nd', 'rd'][n % 10] || 'th');

/** The people of a draft with others in a line of the list: where they came, and how many of their games they won. */
function company(t) {
  if (!t) return null;
  return h('small.company', null, ...t.rows.map((r, i) => r.person && h('span' + (r.you ? '.you' : ''), null, h('b', null, nth(i + 1)), ` ${r.you ? 'You' : r.name}`, rate(r.games) && h('i', { title: RATE }, ' ' + rate(r.games)))).filter(Boolean));
}

const portrait = r => { const a = avatar(); dress(a, r.avatar || '', r.name); return a; };

/** How everybody did, computer players too. */
const placings = t => t && h('section', null, h('h2', null, t.final ? 'Final standings' : 'Standings so far'),
  h('table.standings', null, h('thead', null, h('tr', null, h('th'), h('th', null, 'Player'), h('th', null, 'Matches'), h('th', null, 'Games'), h('th', { title: RATE }, 'Win rate'))),
    h('tbody', null, ...t.rows.map((r, i) => h('tr' + (r.you ? '.mine' : ''), null, h('td', null, String(i + 1)), h('td', null, h('span.one', null, portrait(r), h('span', null, r.name, ' ', ...[...(r.colors || '')].filter(c => 'WUBRG'.includes(c)).map(pip), !r.person && h('small', null, ' computer'), r.leads?.length > 0 && h('small', null, ' with ' + r.leads.map(l => l.name).join(' and '))))),
      h('td', null, `${r.won}–${r.lost}`), h('td', null, r.games.join('–')), h('td', null, rate(r.games) || '–'))))),
  h('details', null, h('summary', null, 'All matches'), h('div.rounds', null, ...t.rounds.map((l, i) => h('section', null, h('h3', null, `Round ${i + 1}`), h('ol.pairs', null, ...l.map(m => {
    const one = k => h('span.one' + (!m.over ? '' : m.wins[k] > m.wins[1 - k] ? '.won' : '.lost'), null, portrait(t.rows[m.rows[k]]), h('span', null, t.rows[m.rows[k]].name));
    return h('li' + (m.rows.some(k => t.rows[k].you) ? '.mine' : ''), null, one(0), h('b', null, m.over || m.wins[0] + m.wins[1] ? m.wins.join('–') : 'vs'), one(1));
  })))))));

/** Who won, and where one came oneself. */
const outcome = t => {
  if (!t?.final) return null;
  const at = t.rows.findIndex(r => r.you);
  return h('section.next', null, h('h2', null, at === 0 ? 'You won the draft!' : `${t.rows[0].name} won the draft`), at > 0 && h('p', null, `You came ${nth(at + 1)} of ${t.rows.length}.`));
};

/** The screens for drafts, drawn on a page of the router. */
export function limited({ screen, title: setTitle }) {
  /** The decks drafted so far, and how they did. */
  async function history() {
    const all = await api('decks');
    const sum = f => all.reduce((n, d) => n + f(d), 0);
    const total = [0, 1, 2].map(i => sum(d => d.games[i]));
    screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, 'Past drafts'), btn('Back', () => back('/'), '.quiet')),
      all.length ? h('p', null, `${all.length} deck${all.length > 1 ? 's' : ''}. Matches: `, h('b', null, `${sum(d => d.won)} won, ${sum(d => d.lost)} lost`), '. Games: ', h('b', null, `${total[0]} won, ${total[1]} lost, ${total[2]} drawn`), rate(total) && `, a win rate of ${rate(total)}`, '.')
        : h('p.muted', null, 'Decks appear here once you have drafted and built one.'),
      h('ul.past', null, ...all.map(d => h('li', null, h('button', { type: 'button', onclick: guard(() => go('/deck/' + d.id)) },
        h('span.what', null, h('b', null, leadNames(d.leads) || d.sets.join(', ')),
          h('small', null, [d.leads?.length && d.sets.join(', '), d.kind === 'sealed' ? 'Sealed' : 'Draft', new Date(d.date).toLocaleDateString(undefined, { dateStyle: 'medium' }), !d.pod && 'against the computer', !d.over && 'still playing'].filter(Boolean).join(' · '))),
        h('span.cost', { title: 'Colors' }, ...[...d.colors].filter(c => 'WUBRG'.includes(c)).map(pip)),
        h('span.score', { title: 'Games won, lost and drawn' }, h('b', null, d.games.join('–')), h('small', null, [d.kind !== 'commander' && `matches ${d.won}–${d.lost}`, rate(d.games)].filter(Boolean).join(' · '))), company(d.table)))))));
  }

  /** A deck that was played, to look at. */
  async function deck(id) {
    const e = await api('event/' + id);
    if (!e.deck?.length) throw new Error('there is no deck in that event yet');
    if (e.fresh) api(`event/${id}/seen`, {}).catch(() => {}); // else it is shown as new again
    setTitle(leadNames(e.leads?.[0]) || title(e));
    await fetchFaces([...e.deck, ...e.pool.map(p => p.n)]);
    const main = count(e.deck), rest = count(e.pool.map(p => p.n));
    const leads = (e.leads?.[0] || []).map(l => l.name), art = pictures(e);
    for (const n of [...e.deck, ...leads]) if (rest[n] && !--rest[n]) delete rest[n];
    screen(h('div.sheet.wide', null, h('header.bar', null, h('h1', null, leadNames(e.leads?.[0]) || title(e)), btn('Back', () => e.fresh ? leave('/') : back('/decks'), '.quiet')),
      outcome(e.table),
      e.pod && e.stage === 'over' && h('div.buttons', null, btn('Play friends with it', () => playFriend(e.kind === 'commander' ? 'cube' : 'regular', 'event:' + id))),
      h('p', null, leads.length ? title(e) + '. ' : '', e.format.games > 1 ? `Matches: ${e.won} won, ${e.lost} lost. ` : '', `Games: ${e.games[0]} won, ${e.games[1]} lost, ${e.games[2]} drawn.`, rate(e.games) && ` Win rate: ${rate(e.games)}.`),
      e.stage === 'play' && h('div.buttons', null, btn('Continue this event', () => go('/event/' + id), '.main')),
      placings(e.table),
      e.matches.length ? h('ol.matches', null, ...matchRows(e)) : null,
      rivals(e),
      h('div.cols.deck', null,
        h('section', null, h('h2', null, `Deck, ${e.deck.length} cards`), curve(main),
          ...(leads.length ? [h('h3', null, 'Commander'), h('ul.cards', null, ...leads.map(n => line(n, 1, null, null, art[n])))] : []), ...groups(main, [], art)),
        h('section', null, h('h2', null, `Not played, ${Object.values(rest).reduce((a, b) => a + b, 0)} cards`), ...groups(rest, [], art)))));
  }

  const need = m => m.need || 2;
  const matchRows = e => e.matches.map((m, i) => h('li', null, h('b', null, `Match ${i + 1}: ${e.seats[m.seat]}`, leadNames(e.leads?.[m.seat]) && h('small', null, ' with ' + leadNames(e.leads[m.seat]))),
    h('span', null, (need(m) > 1 ? `${m.wins[0]} to ${m.wins[1]}, ` : '') + (m.drawn ? `${m.drawn} drawn, ` : '') + (m.wins[0] >= need(m) ? 'won' : m.wins[1] >= need(m) ? 'lost' : m.game ? 'a game is waiting' : 'not over'))));

  /** Everybody else at the table, to play as often as one likes. */
  function rivals(e) {
    if (!e.built || !e.deck?.length) return null;
    const row = (name, seat) => {
      const r = e.rivals.find(x => x.seat === seat) || { games: [0, 0, 0] };
      const lead = leadNames(e.leads?.[seat]), colors = [...(e.colors?.[seat] || '')].filter(c => 'WUBRG'.includes(c));
      const play = async () => {
        const x = await api(`event/${e.id}/rival`, { seat });
        await go('/game/' + x.out.game, { back: location.pathname });
      };
      return h('li', null, h('span', null, h('b', null, name), ' ', ...colors.map(pip), lead && h('small', null, ' with ' + lead)),
        h('span.vs', null, r.games.some(Boolean) && h('span', { title: 'Games won, lost and drawn' }, r.games.join('–')),
          btn(r.game ? 'Return to the game' : r.games.some(Boolean) ? 'Play again' : 'Play', play)));
    };
    const all = h('ol.rivals', null, ...e.seats.map((n, i) => i > 0 && !e.people?.includes(i) && row(n, i)).filter(Boolean));
    const note = h('p.muted', null, 'Play this deck against anyone you drafted with, as often as you like. These games are counted here and not in the event.');
    return e.stage === 'over' ? h('section', null, h('h2', null, 'Play the table'), note, all) : h('details', { open: e.rivals.length > 0 }, h('summary', null, 'Practice against the table'), note, all);
  }

  /** The pictures of an event's cards by name, as they are in the sets they came from. */
  const pictures = e => Object.fromEntries(e.pool.map(p => [p.n, e.cards[p.s + '|' + p.n]?.art]));

  /** Cards by sort, each with its heading. leads are listed first, on their own. */
  function groups(cards, leads = [], art = {}) {
    const names = Object.keys(cards).sort((a, b) => (face(a).cmc - face(b).cmc) || a.localeCompare(b)).filter(n => !leads.includes(n));
    const is = (n, t) => face(n).types.includes(t);
    const group = (t, l) => l.length ? [h('h3', null, `${t}, ${l.reduce((a, n) => a + cards[n], 0)}`), h('ul.cards', null, ...l.map(n => line(n, cards[n], null, null, art[n])))] : [];
    return [...group('Can be your commander', leads), ...group(leads.length ? 'Other creatures' : 'Creatures', names.filter(n => is(n, 'Creature'))),
      ...group('Other spells', names.filter(n => !is(n, 'Creature') && !is(n, 'Land'))), ...group('Lands', names.filter(n => is(n, 'Land') && !is(n, 'Creature')))];
  }

  /** What there is to play. first is the kind of event to begin with. */
  async function lobby(first = 'draft') {
    const [sets, cubes, all] = await Promise.all([api('sets'), api('cubes'), api('events')]);
    const events = all.filter(e => e.stage !== 'over');
    const by = Object.fromEntries([...sets, ...cubes].map(s => [s.code, s]));
    let kind = KINDS[first] ? first : 'draft', cube = cubes[0]?.code, chosen = by[setting('set')] ? setting('set') : sets[0].code, query = '';
    const list = h('div.sets', { role: 'radiogroup', 'aria-label': 'Set' });
    const others = h('div.packs');
    const mixed = {};
    const draw = () => {
      const q = query.toLowerCase();
      list.replaceChildren(...sets.filter(s => !q || (s.name + ' ' + s.code + ' ' + s.date).toLowerCase().includes(q)).map(s => h('label.set', { title: `${s.playable}% of the set's cards can be played` },
        h('input', { type: 'radio', name: 'set', value: s.code, checked: s.code === chosen, onchange: () => { chosen = s.code; setSetting('set', chosen); } }),
        h('b', null, s.name), h('span', null, s.date.slice(0, 4)))));
    };
    const packs = () => {
      others.replaceChildren(...Array.from({ length: kind === 'draft' ? 2 : 5 }, (_, i) => h('label', null, `Pack ${i + 2}`,
        h('select', { onchange: e => { mixed[i] = e.target.value; } }, h('option', { value: '' }, 'Same set'), ...sets.map(s => h('option', { value: s.code, selected: mixed[i] === s.code }, s.name))))));
    };
    const search = h('input', { type: 'search', placeholder: 'Name or year', 'aria-label': 'Search sets', oninput: () => { query = search.value; draw(); } });
    const boosters = h('div.from', null, search, list, h('details', null, h('summary', null, 'Mix sets'), others));
    const marked = h('li', { hidden: !by[cube]?.mark }, 'Cards that can lead your deck are marked in the packs.');
    const cubeList = h('div.from', null, h('div.sets', { role: 'radiogroup', 'aria-label': 'Cube' }, ...cubes.map(c => h('label.set', null,
      h('input', { type: 'radio', name: 'cube', value: c.code, checked: c.code === cube, onchange: () => { cube = c.code; marked.hidden = !c.mark; } }), h('b', null, c.name), h('span', null, `${c.size} cards`)))),
    h('ul.muted', null, h('li', null, 'Three packs of 20 cards. Each holds at least two commanders when it is opened. You take two cards at a time.'),
      marked,
      h('li', null, 'Your deck is 60 cards and your commander. Any card may go in, but basic lands have to be of your commander’s colors.'),
      h('li', null, 'Two commanders can lead together if each has one color or none, or if a card says so, such as a Doctor’s companion.'),
      h('li', null, 'Everybody also gets Command Tower, Commander’s Sphere and The Prismatic Piper.')),
    ...cubes.map(c => h('p.muted', null, h('a', { href: c.from, target: '_blank', rel: 'noopener' }, `See the ${c.name} on CubeCobra`))));
    const pickKind = k => { kind = k; rename('/' + k); packs(); boosters.hidden = k === 'commander'; cubeList.hidden = !boosters.hidden; together.hidden = k === 'sealed'; };
    let together;
    const kinds = h('div.buttons', { role: 'radiogroup', 'aria-label': 'Kind of event' }, ...Object.entries(KINDS).map(([k, [n, t]]) =>
      h('label.starter', null, h('input', { type: 'radio', name: 'kind', value: k, checked: k === kind, onchange: () => pickKind(k) }), h('b', null, n), h('span', null, t))));
    draw();
    screen(h('div.sheet.wide', null, h('header.bar', null, h('h1', null, 'Limited'), h('div.buttons', null, btn('Past drafts', () => go('/decks')), btn('Back', () => leave('/'), '.quiet'))),
      events.length ? h('section', null, h('h2', null, 'Your events'), h('div.menu', null, ...events.map(e => mayQuit(e, btn(`${e.sets.map(c => by[c]?.name || c).join(', ')} ${e.kind === 'commander' ? 'draft' : e.kind}: ${e.pod && e.stage === 'draft' ? 'picking' : STAGE[e.stage](e)}${e.pod ? ', with friends' : ''}`, () => go('/event/' + e.id)))))) : null,
      h('h2', null, 'New event'), kinds, boosters, cubeList,
      h('div.buttons', null, btn('Open the first pack', async () => {
        if (kind === 'commander') { await go('/event/' + (await api('events', { kind, sets: [cube] })).id); return; }
        const codes = [chosen, ...Array.from({ length: kind === 'draft' ? 2 : 5 }, (_, i) => mixed[i] || chosen)];
        await go('/event/' + (await api('events', { kind, sets: codes })).id);
      }, '.main'), together = btn('Draft it with friends', () => friends(kind === 'commander' ? cube : chosen)))));
    pickKind(kind);
    list.querySelector(':checked')?.scrollIntoView({ block: 'nearest' });
  }

  // A draft with others is ended from its own page or the first one.
  const mayQuit = (e, to) => e.pod ? to : withQuit(to, to.textContent, () => quitEvent(e.id, e.stage), render);

  const friends = async code => { const { code: at } = await api('lobby', { kind: 'draft', of: code, set: true }); await go('/friend/' + at); };

  const open = async id => show(await api('event/' + id));

  /** Changing the deck of an event that has begun. */
  async function edit(id) {
    const e = await api('event/' + id);
    if (e.stage === 'draft' || e.stage === 'build' || !e.built) { await go('/event/' + id, { replace: true }); return; }
    await fetchFaces(e.pool.map(p => p.n));
    await build(e);
  }

  async function show(e) {
    if (e.pod && e.stage !== 'build') { await go('/pod/' + e.pod, { replace: true }); return; }
    setTitle(title(e));
    await fetchFaces([...(e.pack || []), ...e.pool].map(p => p.n));
    if (e.stage === 'draft') draft(e);
    else if (e.stage === 'build') await build(e);
    else overview(e);
  }

  const title = e => [...new Set(e.sets.map(s => s.name))].join(', ');

  /** The pack to choose from. live says how it goes when others draft too: take(cards, have), took, status and leave(). */
  function draft(e, live) {
    const n = Math.min(e.format.take, e.pack.length); // how many cards to take now
    let sel = [], busy = false;
    const got = e.pool.length - e.given;
    const first = e.pack.length + got - (e.round - 1) * Math.round((e.pack.length + got) / e.round);
    const take = guard(async () => {
      if (sel.length < n || busy) return;
      busy = true;
      try {
        if (live) {
          await live.take(sel, e.pool.length);
          chose(sel);
          return;
        }
        const r = await api(`event/${e.id}/pick`, { cards: sel, have: e.pool.length });
        await show(r.event);
      } finally { busy = false; }
    });
    const go1 = btn(n > 1 ? `Choose ${n} cards` : 'Choose a card', take, '.main');
    go1.disabled = true;
    // With one card to take, a double click takes it.
    const cards = e.pack.map((p, i) => cardButton(printed(face(p.n), e.cards[p.s + '|' + p.n].art), { ondblclick: () => { if (n === 1) { pick(i); take(); } }, onclick: () => pick(i) }, e.cards[p.s + '|' + p.n].rarity));
    if (e.mark) cards.forEach((el, i) => {
      const { leads } = e.cards[e.pack[i].s + '|' + e.pack[i].n];
      if (leads) el.append(h('span.may-lead', { title: leads === 2 ? 'Can lead your deck together with a commander' : 'Can be your commander' }, leads === 2 ? 'Background' : 'Commander'));
    });
    const pick = i => {
      if (n === 1) sel = [i];
      else if (sel.includes(i)) sel = sel.filter(x => x !== i);
      else sel = [...sel, i].slice(-n);
      cards.forEach((c, k) => { c.classList.toggle('picked', sel.includes(k)); c.setAttribute('aria-pressed', sel.includes(k)); });
      go1.disabled = sel.length < n;
      go1.textContent = sel.length < n ? `Choose ${n - sel.length} more` : 'Take ' + sel.map(k => e.pack[k].n).join(' and ');
    };
    // While others choose, one can still change one's mind.
    const chose = l => {
      if (!go1.isConnected && l !== live.took) return; // the next pack is here
      cards.forEach((c, k) => c.classList.toggle('took', l.includes(k)));
      go1.disabled = true;
      go1.textContent = `You take ${l.map(k => e.pack[k].n).join(' and ')}`;
    };
    const advise = async () => {
      if (!setting('advice', false)) { cards.forEach(c => c.querySelector('.tip')?.remove()); return; }
      const ranks = await think(e.format.leads ? 'rank commander' : 'rank', { pack: known(e, e.pack), pool: known(e, e.pool) });
      ranks.slice(0, 3).forEach((r, i) => cards[r.card].append(h('span.tip', { title: 'What the computer would take' }, ['1st', '2nd', '3rd'][i])));
    };
    const advice = h('input', { type: 'checkbox', checked: setting('advice', false), onchange: guard(() => { setSetting('advice', advice.checked); return advise(); }) });
    // What Forge shows over its cards: how early one is picked, whatever has been drafted.
    const rate = () => cards.forEach((el, i) => {
      el.querySelector('.rating')?.remove();
      const c = e.cards[e.pack[i].s + '|' + e.pack[i].n];
      if (!setting('ratings', false) || c.kind === 'basic') return;
      const n = Math.max(0, Math.min(99, c.score));
      const grade = n >= 90 ? 'S' : n >= 80 ? 'A' : n >= 60 ? 'B' : n >= 25 ? 'C' : 'D';
      el.append(h('span.rating.g-' + grade, { title: `Rated ${n} of 99${c.guess ? ', which is an estimate' : ''}` }, h('b', null, grade), (c.guess ? '~' : '') + n));
    });
    const ratings = h('input', { type: 'checkbox', checked: setting('ratings', false), onchange: () => { setSetting('ratings', ratings.checked); rate(); } });
    const mine = count(e.pool.map(p => p.n));
    const names = Object.keys(mine).sort((a, b) => (face(a).cmc - face(b).cmc) || a.localeCompare(b));
    const info = Object.fromEntries(e.pool.map(p => [p.n, e.cards[p.s + '|' + p.n]]));
    const leads = e.format.leads ? names.filter(n => info[n].leads) : [];
    // On a phone these two wait in drawers behind buttons, so that the pack gets the screen.
    const hints = h('div.hints', { id: 'draft-hints' }, h('label', null, advice, ' Show what the computer would take'),
      h('label', { title: 'How early each card is usually picked, from 0 to 99, not counting what you have drafted' }, ratings, ' Show card ratings'));
    const pool = h('section.pool', { id: 'draft-pool' }, h('h2', null, `Your ${e.pool.length} cards`), curve(mine), ...groups(mine, leads, pictures(e)));
    const drawers = [[pool, e.pool.length === 1 ? '1 card' : `${e.pool.length} cards`], [hints, 'Hints']].map(([box, text]) =>
      [box, h('button.tab', { type: 'button', 'aria-expanded': 'false', 'aria-controls': box.id, onclick: () => slide(box) }, text)]);
    // Opens a drawer and closes the other, or closes the one that is open.
    const slide = which => drawers.forEach(([box, tab]) => {
      const on = box === which && !box.classList.contains('open');
      box.classList.toggle('open', on);
      tab.setAttribute('aria-expanded', on);
    });
    screen(h('div.sheet.wide.draft', { onkeydown: k => { if (k.key === 'Escape') slide(); } },
      h('header.bar', null, h('h1', null, title(e)), h('p', null, `Pack ${e.round} of ${e.sets.length}, pick ${(first - e.pack.length) / e.format.take + 1} of ${Math.ceil(first / e.format.take)}`, live?.status),
        h('div.buttons', null, hints, ...drawers.map(([, tab]) => tab), go1, btn('Leave for now', () => live ? live.leave() : toLobby(e), '.quiet'))),
      h('div.cols', null, h('section.pack', { onclick: () => slide() }, h('div.grid', null, ...cards)), pool)));
    rate();
    if (live?.took) { sel = [...live.took]; cards.forEach((c, k) => c.classList.toggle('picked', sel.includes(k))); chose(live.took); }
    guard(advise)();
  }

  /** What there is to see while others have all the packs. */
  function idle(e, { list, lost, leave, quit }) {
    const mine = count(e.pool.map(p => p.n)), info = Object.fromEntries(e.pool.map(p => [p.n, e.cards[p.s + '|' + p.n]]));
    screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, title(e)), btn('Leave for now', leave, '.quiet')), lost,
      h('section.next', null, h('h2', null, 'No pack for you at the moment'), list,
        h('p', null, 'The next one shows up here as soon as somebody passes it. You can also close this page and come back later: the draft is on your home page.'), h('div.buttons', null, btn('Leave or cancel the draft', quit, '.quiet'))),
      h('section', null, h('h2', null, `Your ${e.pool.length} cards, pack ${e.round} of ${e.sets.length}`), curve(mine), ...groups(mine, e.format.leads ? Object.keys(mine).filter(n => info[n].leads) : [], pictures(e)))));
  }

  async function build(e) {
    const first = e.stage === 'build';
    const best = () => think(e.format.leads ? 'build commander' : 'build', { pool: known(e, e.pool) });
    const { deck, leads } = e.deck?.length ? { deck: e.deck, leads: e.leads?.[0] } : await best().catch(() => ({ deck: [] }));
    screen(await deckEditor({
      title: 'Your deck', art: pictures(e), owned: count(e.pool.map(p => p.n)), deck, size: e.format.deck, exact: e.format.exact,
      command: e.format.leads && { leads: leads || [], cards: Object.fromEntries(known(e, e.pool).map(c => [c.name, c])) }, saveText: 'Play this deck',
      tools: ed => [btn('Build it for me', async () => { const b = await best(); ed.set(b.deck, b.leads); toast('The computer built a deck from your cards'); })],
      save: async (deck, leads) => { e = (await api(`event/${e.id}/deck`, { deck, leads })).event; },
      back: saved => e.pod ? leave('/pod/' + e.pod) : !first ? leave('/event/' + e.id) : saved ? overview(e) : toLobby(e),
    }));
  }

  function overview(e) {
    const rows = matchRows(e);
    const now = e.matches.at(-1);
    const fresh = !now || Math.max(...now.wins) >= need(now);
    const play = async () => {
      const r = await api(`event/${e.id}/play`, {});
      await go('/game/' + r.out.game, { back: '/event/' + e.id });
    };
    screen(h('div.sheet', null, h('h1', null, title(e)),
      h('p', null, e.stage === 'over' ? `The event is over: ${e.won} won, ${e.lost} lost.` : e.format.games > 1 ? `${e.rounds} matches, each the best of three games.` : `${e.rounds} matches of one game each.`),
      leadNames(e.leads?.[0]) && h('p', null, 'Your commander: ', h('b', null, leadNames(e.leads[0]))),
      rows.length ? h('ol.matches', null, ...rows) : null,
      h('div.buttons', null,
        e.stage === 'play' && btn(now?.game ? 'Return to the game' : fresh ? `Play match ${e.matches.length + 1}` : 'Next game', play, '.main'),
        (e.stage === 'play' ? !now?.game : e.built) && btn('Change your deck', () => go(`/event/${e.id}/deck`)),
        e.deck?.length && btn('See your deck', () => go('/deck/' + e.id)),
        btn('Back', () => toLobby(e), e.stage === 'over' ? '.main' : ''),
        e.stage === 'play' && btn('Drop out', async () => { if (await quitEvent(e.id, e.stage)) await show(await api('event/' + e.id)); }, '.quiet')),
      rivals(e)));
  }

  return { draft, idle, lobby, open, history, deck, edit };
}
