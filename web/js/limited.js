// Drafts and sealed events: choosing a set, picking, building, and the matches.
import { h, api, btn, guard, toast, setting, setSetting } from './util.js';
import { fetchFaces, face, cardButton } from './cards.js';
import { deckEditor, line, curve, count } from './decks.js';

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
const leadNames = l => (l || []).map(x => x.name).join(' and ');

/** screen shows elements; go holds the ways out: home() and duel(id, back). */
export function limited(screen, go) {
  /** What there is to play. first is the kind of event to begin with. */
  async function lobby(first = 'draft') {
    const [sets, cubes, events] = await Promise.all([api('sets'), api('cubes'), api('events')]);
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
    const cubeList = h('div.from', null, h('div.sets', { role: 'radiogroup', 'aria-label': 'Cube' }, ...cubes.map(c => h('label.set', null,
      h('input', { type: 'radio', name: 'cube', value: c.code, checked: c.code === cube, onchange: () => { cube = c.code; } }), h('b', null, c.name), h('span', null, `${c.size} cards`)))),
    h('ul.muted', null, h('li', null, 'Three packs of 20 cards, each with at least two commanders. You take two cards at a time.'),
      h('li', null, 'Your deck is 60 cards and your commander. Any card may go in, but basic lands have to be of your commander’s colors.'),
      h('li', null, 'Two commanders can lead together if each has one color or none, or if a card says so, such as a Doctor’s companion.'),
      h('li', null, 'Everybody also gets Command Tower, Commander’s Sphere and The Prismatic Piper.')),
    ...cubes.map(c => h('p.muted', null, h('a', { href: c.from, target: '_blank', rel: 'noopener' }, `See the ${c.name} on CubeCobra`))));
    const pickKind = k => { kind = k; packs(); boosters.hidden = k === 'commander'; cubeList.hidden = !boosters.hidden; };
    const kinds = h('div.buttons', { role: 'radiogroup', 'aria-label': 'Kind of event' }, ...Object.entries(KINDS).map(([k, [n, t]]) =>
      h('label.starter', null, h('input', { type: 'radio', name: 'kind', value: k, checked: k === kind, onchange: () => pickKind(k) }), h('b', null, n), h('span', null, t))));
    draw();
    pickKind(kind);
    screen(h('div.sheet.wide', null, h('header.bar', null, h('h1', null, 'Limited'), btn('Back', go.home, '.quiet')),
      events.length ? h('section', null, h('h2', null, 'Your events'), h('div.menu', null, ...events.map(e => btn(`${e.sets.map(c => by[c]?.name || c).join(', ')} ${e.kind === 'commander' ? 'draft' : e.kind}: ${STAGE[e.stage](e)}`, () => open(e.id), e.stage === 'over' ? '.quiet' : '')))) : null,
      h('h2', null, 'New event'), kinds, boosters, cubeList,
      h('div.buttons', null, btn('Open the first pack', async () => {
        if (kind === 'commander') { await show(await api('events', { kind, sets: [cube] })); return; }
        const codes = [chosen, ...Array.from({ length: kind === 'draft' ? 2 : 5 }, (_, i) => mixed[i] || chosen)];
        await show(await api('events', { kind, sets: codes }));
      }, '.main'))));
    list.querySelector(':checked')?.scrollIntoView({ block: 'nearest' });
  }

  const open = async id => show(await api('event/' + id));

  async function show(e) {
    await fetchFaces([...(e.pack || []), ...e.pool].map(p => p.n));
    if (e.stage === 'draft') draft(e);
    else if (e.stage === 'build') await build(e);
    else overview(e);
  }

  const title = e => [...new Set(e.sets.map(s => s.name))].join(', ');

  function draft(e) {
    const n = Math.min(e.format.take, e.pack.length); // how many cards to take now
    let sel = [], busy = false;
    const got = e.pool.length - e.given;
    const first = e.pack.length + got - (e.round - 1) * Math.round((e.pack.length + got) / e.round);
    const take = guard(async () => {
      if (sel.length < n || busy) return;
      busy = true;
      try {
        const r = await api(`event/${e.id}/pick`, { cards: sel, have: e.pool.length });
        await show(r.event);
      } finally { busy = false; }
    });
    const go1 = btn(n > 1 ? `Choose ${n} cards` : 'Choose a card', take, '.main');
    go1.disabled = true;
    // With one card to take, a double click takes it.
    const cards = e.pack.map((p, i) => cardButton(p.n, { ondblclick: () => { if (n === 1) { pick(i); take(); } }, onclick: () => pick(i) }, e.cards[p.s + '|' + p.n].rarity));
    const pick = i => {
      if (n === 1) sel = [i];
      else if (sel.includes(i)) sel = sel.filter(x => x !== i);
      else sel = [...sel, i].slice(-n);
      cards.forEach((c, k) => { c.classList.toggle('picked', sel.includes(k)); c.setAttribute('aria-pressed', sel.includes(k)); });
      go1.disabled = sel.length < n;
      go1.textContent = sel.length < n ? `Choose ${n - sel.length} more` : 'Take ' + sel.map(k => e.pack[k].n).join(' and ');
    };
    const advise = async () => {
      if (!setting('advice', false)) { cards.forEach(c => c.querySelector('.tip')?.remove()); return; }
      const ranks = await think(e.format.leads ? 'rank commander' : 'rank', { pack: known(e, e.pack), pool: known(e, e.pool) });
      ranks.slice(0, 3).forEach((r, i) => cards[r.card].append(h('span.tip', { title: 'What the computer would take' }, ['1st', '2nd', '3rd'][i])));
    };
    const advice = h('input', { type: 'checkbox', checked: setting('advice', false), onchange: guard(() => { setSetting('advice', advice.checked); return advise(); }) });
    const mine = count(e.pool.map(p => p.n));
    const names = Object.keys(mine).sort((a, b) => (face(a).cmc - face(b).cmc) || a.localeCompare(b));
    const info = Object.fromEntries(e.pool.map(p => [p.n, e.cards[p.s + '|' + p.n]]));
    const leads = e.format.leads ? names.filter(n => info[n].leads) : [];
    const group = (t, l) => l.length ? [h('h3', null, `${t}, ${l.reduce((a, n) => a + mine[n], 0)}`), h('ul.cards', null, ...l.map(n => line(n, mine[n])))] : [];
    screen(h('div.sheet.wide.draft', null,
      h('header.bar', null, h('h1', null, title(e)), h('p', null, `Pack ${e.round} of ${e.sets.length}, pick ${(first - e.pack.length) / e.format.take + 1} of ${Math.ceil(first / e.format.take)}`),
        h('div.buttons', null, h('label', null, advice, ' Show what the computer would take'), go1, btn('Leave for now', () => lobby(e.kind), '.quiet'))),
      h('div.cols', null, h('section.pack', null, h('div.grid', null, ...cards)),
        h('section.pool', null, h('h2', null, `Your ${e.pool.length} cards`), curve(mine),
          ...group('Can be your commander', leads),
          ...group(leads.length ? 'Other creatures' : 'Creatures', names.filter(n => face(n).types.includes('Creature') && !leads.includes(n))), ...group('Other spells', names.filter(n => !/Creature|Land/.test(face(n).types) && !leads.includes(n))),
          ...group('Lands', names.filter(n => face(n).types.includes('Land') && !face(n).types.includes('Creature') && !leads.includes(n)))))));
    guard(advise)();
  }

  async function build(e) {
    const best = () => think(e.format.leads ? 'build commander' : 'build', { pool: known(e, e.pool) });
    const { deck, leads } = e.deck?.length ? { deck: e.deck, leads: e.leads?.[0] } : await best().catch(() => ({ deck: [] }));
    screen(await deckEditor({
      title: 'Your deck', owned: count(e.pool.map(p => p.n)), deck, size: e.format.deck, exact: e.format.exact,
      command: e.format.leads && { leads: leads || [], cards: Object.fromEntries(known(e, e.pool).map(c => [c.name, c])) }, saveText: 'Play this deck',
      tools: ed => [btn('Build it for me', async () => { const b = await best(); ed.set(b.deck, b.leads); toast('The computer built a deck from your cards'); })],
      save: async (deck, leads) => { e = (await api(`event/${e.id}/deck`, { deck, leads })).event; },
      back: saved => saved || e.stage !== 'build' ? overview(e) : lobby(e.kind),
    }));
  }

  function overview(e) {
    const need = m => m.need || 2;
    const rows = e.matches.map((m, i) => h('li', null, h('b', null, `Match ${i + 1}: ${e.seats[m.seat]}`, leadNames(e.leads?.[m.seat]) && h('small', null, ' with ' + leadNames(e.leads[m.seat]))),
      h('span', null, (need(m) > 1 ? `${m.wins[0]} to ${m.wins[1]}, ` : '') + (m.wins[0] >= need(m) ? 'won' : m.wins[1] >= need(m) ? 'lost' : m.game ? 'a game is waiting' : 'not over'))));
    const now = e.matches.at(-1);
    const fresh = !now || Math.max(...now.wins) >= need(now);
    const play = async () => {
      const r = await api(`event/${e.id}/play`, {});
      go.duel(r.out.game, () => open(e.id));
    };
    screen(h('div.sheet', null, h('h1', null, title(e)),
      h('p', null, e.stage === 'over' ? `The event is over: ${e.won} won, ${e.lost} lost.` : e.format.games > 1 ? `${e.rounds} matches, each the best of three games.` : `${e.rounds} matches of one game each.`),
      leadNames(e.leads?.[0]) && h('p', null, 'Your commander: ', h('b', null, leadNames(e.leads[0]))),
      rows.length ? h('ol.matches', null, ...rows) : null,
      e.colors ? h('p.muted', null, 'At the table: ' + e.seats.map((s, i) => `${s} (${e.colors[i] || 'no deck'})`).join(', ')) : null,
      h('div.buttons', null,
        e.stage === 'play' && btn(now?.game ? 'Return to the game' : fresh ? `Play match ${e.matches.length + 1}` : 'Next game', play, '.main'),
        e.stage === 'play' && !now?.game && btn('Change your deck', () => build(e)),
        btn('Back', () => lobby(e.kind), e.stage === 'over' ? '.main' : ''),
        e.stage === 'play' && btn('Drop out', async () => { if (confirm('Leave this event for good?')) await show((await api(`event/${e.id}/drop`, {})).event); }, '.quiet'))));
  }

  return { lobby, open };
}
