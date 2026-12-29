// The deck editor, for the adventure and for drafts alike.
import { h, btn, toast } from './util.js';
import { fetchFaces, face, printed, costPips, hidePreview, previewOn } from './cards.js';

export const BASICS = ['Plains', 'Island', 'Swamp', 'Mountain', 'Forest'];
const COLORS = ['White', 'Blue', 'Black', 'Red', 'Green'];
export const count = l => l.reduce((m, c) => { m[c] = (m[c] || 0) + 1; return m; }, {});
export const flat = m => Object.entries(m).flatMap(([n, k]) => Array(k).fill(n));
const sum = m => Object.values(m).reduce((a, b) => a + b, 0);
const byCost = (a, b) => (face(a).cmc - face(b).cmc) || a.localeCompare(b);

/** One line of a list of cards. */
export function line(name, n, onclick, extra, art) {
  const f = printed(face(name), art);
  const b = h('button', { type: 'button', onclick }, h('span.n', null, String(n)), h('span.nm', null, name), f.pt || f.loy ? h('small', null, f.pt || f.loy) : null, costPips(f.cost));
  b.classList.add('r-' + (f.rarity || 'C'));
  previewOn(b, () => f);
  return h('li', null, b, extra);
}

/** How many cards there are of each cost, as bars. */
export function curve(cards) {
  const costs = [0, 0, 0, 0, 0, 0, 0];
  let lands = 0;
  for (const [n, k] of Object.entries(cards)) {
    if (face(n).types.includes('Land')) lands += k; else costs[Math.min(6, face(n).cmc)] += k;
  }
  const top = Math.max(...costs, 1);
  return h('div.curve', null, ...costs.map((n, i) => h('span', { title: `${n} cards of cost ${i}${i === 6 ? ' or more' : ''}` }, h('i', { style: `height:${n / top * 44}px` }), `${i}${i === 6 ? '+' : ''}`)), h('span.lands', null, `${lands} lands`));
}

/**
 * Builds the editor's element.
 * owned: cards by name; deck: names; save(names) keeps the deck; back() leaves;
 * tools: more buttons, given set(names, leads) to change the deck; extra(name): something beside each spare card.
 * art: the pictures of cards, by name, for those that are not to have the usual one.
 * size: how many cards a deck has at least, or exactly. command: for decks with commanders, the
 * leads there are ({ name, color }) and what is known of the cards; save then gets the leads as well.
 */
export async function deckEditor({ title, owned, deck: names, save, back, tools, extra, size: want = 40, exact, command, art = {}, saveText = 'Save and close' }) {
  let deck = count(names), query = '', dirty = false;
  let leads = command ? [...command.leads] : [];
  const LANDS = command ? [...BASICS, 'Wastes'] : BASICS;
  await fetchFaces([...Object.keys(owned), ...names, ...LANDS]);
  const search = h('input', { type: 'search', placeholder: 'Name, type or rules text', 'aria-label': 'Search your cards', oninput: () => { query = search.value.toLowerCase(); draw(); } });
  const left = h('ul.cards'), right = h('ul.cards'), size = h('b'), bars = h('div'), spare = h('h2');
  const add = n => { deck[n] = (deck[n] || 0) + 1; changed(); };
  const drop = n => { if (!--deck[n]) delete deck[n]; changed(); };
  const changed = () => { dirty = true; hidePreview(); draw(); };
  const store = async () => { await save(flat(deck), leads); dirty = false; };

  // Commanders. The server has the last word on which can lead together.
  const chief = h('div.command');
  const known = n => command.cards[n];
  const identity = () => leads.reduce((c, l) => c | known(l.name).identity | (l.color || 0), 0);
  const bits = c => [1, 2, 4, 8, 16].filter(b => c & b).length;
  const free = c => c.partner === '*' || bits(c.identity || 0) < 2;
  const DOCTOR = 'the Doctor'; // what a Doctor's companion has for a partner
  const pair = (a, b) => a.leads + b.leads < 4 && (a.leads === 2 ? free(b) : b.leads === 2 ? free(a) : a.partner === DOCTOR && b.doctor || b.partner === DOCTOR && a.doctor || a.partner && a.partner !== DOCTOR && (a.partner === b.name || a.partner === b.partner) || free(a) && free(b));
  const lead = n => { // beside the one there is, if they can be partners; otherwise in its place
    const with_ = leads.length === 1 && pair(known(leads[0].name), known(n)) ? leads : [];
    leads = [...with_, { name: n, color: known(n).chooses ? 1 : 0 }];
    if (deck[n] && !--deck[n]) delete deck[n];
    changed();
  };
  const unlead = n => { leads = leads.filter(l => l.name !== n); changed(); };
  const basicOk = n => !command || n === 'Wastes' || !BASICS.includes(n) || !!(identity() & 1 << BASICS.indexOf(n));
  const star = n => known(n)?.leads ? h('button.star', { type: 'button', title: `Make ${n} your commander`, 'aria-label': `Make ${n} your commander`, onclick: () => lead(n) }, '★') : null;
  function drawChief() {
    const colors = COLORS.filter((_, i) => identity() & 1 << i);
    const stray = Object.keys(deck).filter(n => !basicOk(n));
    chief.replaceChildren(h('h2', null, leads.length > 1 ? 'Your commanders' : 'Your commander'),
      h('ul.cards', null, ...leads.map(l => line(l.name, 1, () => unlead(l.name), known(l.name).chooses ? h('select', { 'aria-label': `Color of ${l.name}`, onchange: e => { l.color = +e.target.value; changed(); } },
        ...COLORS.map((c, i) => h('option', { value: 1 << i, selected: l.color === 1 << i }, c))) : null, art[l.name]))),
      h('p.muted', null, leads.length ? `Basic lands: ${colors.join(', ') || 'Wastes only'}.` : 'Click the ★ beside a legendary creature to choose it.'),
      ...(stray.length ? [h('p.dear', null, `Not of your commander’s colors: ${stray.join(', ')}`)] : []));
  }
  const more = { set: (l, c) => { deck = count(l); if (command) leads = c || []; changed(); }, store: async () => { if (dirty) await store(); }, own: o => { owned = o; draw(); } };
  function draw() {
    const total = sum(deck);
    size.textContent = exact ? `${total} of ${want} cards` : total + ' cards';
    size.className = total < want || exact && total > want ? 'dear' : '';
    if (command) drawChief();
    bars.replaceChildren(curve(deck));
    left.replaceChildren(...Object.keys(deck).sort(byCost).map(n => line(n, deck[n], () => drop(n), command && star(n), art[n])));
    const free = Object.keys(owned).map(n => [n, owned[n] - (deck[n] || 0) - leads.filter(l => l.name === n).length])
      .filter(([n, k]) => k > 0 && !LANDS.includes(n) && (!query || (n + face(n).types + face(n).text).toLowerCase().includes(query)));
    const lands = LANDS.filter(basicOk);
    spare.textContent = `Not in your deck (${free.reduce((a, [, k]) => a + k, 0)})`;
    right.replaceChildren(...(query ? [] : lands.map(n => line(n, '∞', () => add(n), null, art[n]))), ...free.sort((a, b) => byCost(a[0], b[0])).map(([n, k]) => line(n, k, () => add(n), command ? star(n) : extra?.(n, more), art[n])));
  }
  draw();
  const page = h('div.sheet.wide.decks', null,
    h('header.bar', null, h('h1', null, title), h('div.buttons', null, ...(tools?.(more) || []),
      btn(saveText, async () => {
        if (sum(deck) < want || exact && sum(deck) > want) { toast(`A deck needs ${exact ? 'exactly' : 'at least'} ${want} cards`); return; }
        if (command && !leads.length) { toast('Choose a commander'); return; }
        await store(); await back(true);
      }, '.main'),
      btn('Close without saving', () => { if (!dirty || confirm('Discard your changes?')) { dirty = false; return back(false); } }, '.quiet'))),
    h('div.cols', null, h('section', null, command && chief, h('h2', null, 'In your deck, ', size), bars, left), h('section', null, spare, search, right)));
  page.unsaved = () => dirty; // see router.js
  return page;
}
