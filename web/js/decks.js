// The deck editor, for the adventure and for drafts alike.
import { h, btn, toast } from './util.js';
import { fetchFaces, face, costPips, hidePreview, previewOn } from './cards.js';

export const BASICS = ['Plains', 'Island', 'Swamp', 'Mountain', 'Forest'];
export const count = l => l.reduce((m, c) => { m[c] = (m[c] || 0) + 1; return m; }, {});
export const flat = m => Object.entries(m).flatMap(([n, k]) => Array(k).fill(n));
const sum = m => Object.values(m).reduce((a, b) => a + b, 0);
const byCost = (a, b) => (face(a).cmc - face(b).cmc) || a.localeCompare(b);

/** One line of a list of cards. */
export function line(name, n, onclick, extra) {
  const f = face(name);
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
 * tools: more buttons, given set(names) to change the deck; extra(name): something beside each spare card.
 */
export async function deckEditor({ title, owned, deck: names, save, back, tools, extra, saveText = 'Save and close' }) {
  let deck = count(names), query = '', dirty = false;
  await fetchFaces([...Object.keys(owned), ...names, ...BASICS]);
  const search = h('input', { type: 'search', placeholder: 'Name, type or rules text', 'aria-label': 'Search your cards', oninput: () => { query = search.value.toLowerCase(); draw(); } });
  const left = h('ul.cards'), right = h('ul.cards'), size = h('b'), bars = h('div'), spare = h('h2');
  const add = n => { deck[n] = (deck[n] || 0) + 1; changed(); };
  const drop = n => { if (!--deck[n]) delete deck[n]; changed(); };
  const changed = () => { dirty = true; hidePreview(); draw(); };
  const store = async () => { await save(flat(deck)); dirty = false; };
  const more = { set: l => { deck = count(l); changed(); }, store: async () => { if (dirty) await store(); }, own: o => { owned = o; draw(); } };
  function draw() {
    const total = sum(deck);
    size.textContent = total + ' cards';
    size.className = total < 40 ? 'dear' : '';
    bars.replaceChildren(curve(deck));
    left.replaceChildren(...Object.keys(deck).sort(byCost).map(n => line(n, deck[n], () => drop(n))));
    const free = Object.keys(owned).map(n => [n, owned[n] - (deck[n] || 0)])
      .filter(([n, k]) => k > 0 && !BASICS.includes(n) && (!query || (n + face(n).types + face(n).text).toLowerCase().includes(query)));
    spare.textContent = `Not in your deck (${free.reduce((a, [, k]) => a + k, 0)})`;
    right.replaceChildren(...(query ? [] : BASICS.map(n => line(n, '∞', () => add(n)))), ...free.sort((a, b) => byCost(a[0], b[0])).map(([n, k]) => line(n, k, () => add(n), extra?.(n, more))));
  }
  draw();
  return h('div.sheet.wide.decks', null,
    h('header.bar', null, h('h1', null, title), h('div.buttons', null, ...(tools?.(more) || []),
      btn(saveText, async () => { if (sum(deck) < 40) { toast('A deck needs at least 40 cards'); return; } await store(); await back(true); }, '.main'),
      btn('Close without saving', () => { if (!dirty || confirm('Discard your changes?')) return back(false); }, '.quiet'))),
    h('div.cols', null, h('section', null, h('h2', null, 'In your deck, ', size), bars, left), h('section', null, spare, search, right)));
}
