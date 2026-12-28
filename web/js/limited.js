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

/** screen shows elements; go holds the ways out: home() and duel(id, back). */
export function limited(screen, go) {
  async function lobby() {
    const [sets, events] = await Promise.all([api('sets'), api('events')]);
    const by = Object.fromEntries(sets.map(s => [s.code, s]));
    let kind = 'draft', chosen = by[setting('set')] ? setting('set') : sets[0].code, query = '';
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
    const kinds = h('div.buttons', { role: 'radiogroup', 'aria-label': 'Kind of event' }, ...[['draft', 'Booster draft', 'Three packs, eight at the table'], ['sealed', 'Sealed', 'Six packs, all yours']].map(([k, n, t]) =>
      h('label.starter', null, h('input', { type: 'radio', name: 'kind', checked: k === kind, onchange: () => { kind = k; packs(); } }), h('b', null, n), h('span', null, t))));
    draw();
    packs();
    screen(h('div.sheet.wide', null, h('header.bar', null, h('h1', null, 'Limited'), btn('Back', go.home, '.quiet')),
      events.length ? h('section', null, h('h2', null, 'Your events'), h('div.menu', null, ...events.map(e => btn(`${e.sets.map(c => by[c]?.name || c).join(', ')} ${e.kind}: ${STAGE[e.stage](e)}`, () => open(e.id), e.stage === 'over' ? '.quiet' : '')))) : null,
      h('h2', null, 'New event'), kinds, search, list,
      h('details', null, h('summary', null, 'Mix sets'), others),
      h('div.buttons', null, btn('Open the first pack', async () => {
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
    let sel = -1, busy = false;
    const first = e.pack.length + e.pool.length - (e.round - 1) * Math.round((e.pack.length + e.pool.length) / e.round);
    const take = guard(async () => {
      if (sel < 0 || busy) return;
      busy = true;
      try {
        const r = await api(`event/${e.id}/pick`, { card: sel, have: e.pool.length });
        await show(r.event);
      } finally { busy = false; }
    });
    const go1 = btn('Choose a card', take, '.main');
    go1.disabled = true;
    const cards = e.pack.map((p, i) => cardButton(p.n, { ondblclick: () => { pick(i); take(); }, onclick: () => pick(i) }));
    const pick = i => {
      sel = i;
      cards.forEach((c, k) => { c.classList.toggle('picked', k === i); c.setAttribute('aria-pressed', k === i); });
      go1.disabled = false;
      go1.textContent = 'Take ' + e.pack[i].n;
    };
    const advise = async () => {
      if (!setting('advice', false)) { cards.forEach(c => c.querySelector('.tip')?.remove()); return; }
      const ranks = await think('rank', { pack: known(e, e.pack), pool: known(e, e.pool) });
      ranks.slice(0, 3).forEach((r, i) => cards[r.card].append(h('span.tip', { title: 'What the computer would take' }, ['1st', '2nd', '3rd'][i])));
    };
    const advice = h('input', { type: 'checkbox', checked: setting('advice', false), onchange: guard(() => { setSetting('advice', advice.checked); return advise(); }) });
    const mine = count(e.pool.map(p => p.n));
    const names = Object.keys(mine).sort((a, b) => (face(a).cmc - face(b).cmc) || a.localeCompare(b));
    const group = (t, l) => l.length ? [h('h3', null, `${t}, ${l.reduce((a, n) => a + mine[n], 0)}`), h('ul.cards', null, ...l.map(n => line(n, mine[n])))] : [];
    screen(h('div.sheet.wide.draft', null,
      h('header.bar', null, h('h1', null, title(e)), h('p', null, `Pack ${e.round} of ${e.sets.length}, pick ${first - e.pack.length + 1} of ${first}`),
        h('div.buttons', null, h('label', null, advice, ' Show what the computer would take'), go1, btn('Leave for now', lobby, '.quiet'))),
      h('div.cols', null, h('section.pack', null, h('div.grid', null, ...cards)),
        h('section.pool', null, h('h2', null, `Your ${e.pool.length} cards`), curve(mine),
          ...group('Creatures', names.filter(n => face(n).types.includes('Creature'))), ...group('Other spells', names.filter(n => !/Creature|Land/.test(face(n).types))),
          ...group('Lands', names.filter(n => face(n).types.includes('Land') && !face(n).types.includes('Creature')))))));
    guard(advise)();
  }

  async function build(e) {
    const best = () => think('build', { pool: known(e, e.pool) });
    const deck = e.deck?.length ? e.deck : await best().catch(() => []);
    screen(await deckEditor({
      title: 'Your deck', owned: count(e.pool.map(p => p.n)), deck, saveText: 'Play this deck',
      tools: ed => [btn('Build it for me', async () => { ed.set(await best()); toast('The computer built a deck from your cards'); })],
      save: async l => { e = (await api(`event/${e.id}/deck`, { deck: l })).event; },
      back: saved => saved || e.stage !== 'build' ? overview(e) : lobby(),
    }));
  }

  function overview(e) {
    const rows = e.matches.map((m, i) => h('li', null, h('b', null, `Match ${i + 1}: ${e.seats[m.seat]}`), h('span', null, `${m.wins[0]} to ${m.wins[1]}` + (m.wins[0] >= 2 ? ', won' : m.wins[1] >= 2 ? ', lost' : m.game ? ', a game is waiting' : ''))));
    const now = e.matches.at(-1);
    const fresh = !now || now.wins[0] >= 2 || now.wins[1] >= 2;
    const play = async () => {
      const r = await api(`event/${e.id}/play`, {});
      go.duel(r.out.game, () => open(e.id));
    };
    screen(h('div.sheet', null, h('h1', null, title(e)),
      h('p', null, e.stage === 'over' ? `The event is over: ${e.won} won, ${e.lost} lost.` : `${e.rounds} matches, each the best of three games.`),
      rows.length ? h('ol.matches', null, ...rows) : null,
      e.colors ? h('p.muted', null, 'At the table: ' + e.seats.map((s, i) => `${s} (${e.colors[i] || 'no deck'})`).join(', ')) : null,
      h('div.buttons', null,
        e.stage === 'play' && btn(now?.game ? 'Return to the game' : fresh ? `Play match ${e.matches.length + 1}` : 'Next game', play, '.main'),
        e.stage === 'play' && !now?.game && btn('Change your deck', () => build(e)),
        btn('Back', lobby, e.stage === 'over' ? '.main' : ''),
        e.stage === 'play' && btn('Drop out', async () => { if (confirm('Leave this event for good?')) await show((await api(`event/${e.id}/drop`, {})).event); }, '.quiet'))));
  }

  return { lobby, open };
}
