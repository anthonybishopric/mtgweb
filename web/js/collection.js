// The cards that somebody has in the adventure, and which of them to sell.
import { api, h, btn, toast, dialog, guard, setting, setSetting } from './util.js';
import { fetchFaces, face, hidePreview } from './cards.js';
import { BASICS, byCost, line, sifter, syntaxHelp } from './decks.js';
import { keyed } from './keys.js';
import { back } from './router.js';
import { deliberate } from './shop.js';

const gold = n => `${n.toLocaleString('en')} gold`;
const cards = n => `${n.toLocaleString('en')} card${n === 1 ? '' : 's'}`;

export async function collection({ screen }) {
  let { save, out } = await api('adventure/cards', {});
  const all = () => Object.keys(save.cards).filter(n => !BASICS.includes(n)); // those are free
  const spare = n => Math.max(0, (save.cards[n] || 0) - (out.used[n] || 0)), worth = n => out.prices[face(n).rarity] || 0;
  await fetchFaces(all());

  // What is marked is kept in this browser, so that it can be chosen anywhere and sold in the next town.
  const key = 'sale.' + save.seed, marks = setting(key, {});
  const mark = (n, k) => { k = Math.min(Math.max(0, k), spare(n)); if (k) marks[n] = k; else delete marks[n]; };
  const tidy = () => { for (const n of Object.keys(marks)) mark(n, save.cards[n] ? marks[n] : 0); setSetting(key, marks); };
  tidy();

  let query = '', show = 'all';
  const wrong = h('p.dear', { role: 'status', hidden: true });
  const say = text => { wrong.textContent = text; wrong.hidden = !text; };
  const list = h('ul.cards.own'), purse = h('span'), shown = h('p.muted', { role: 'status' }), total = h('b'), note = h('small');
  const sift = sifter(all, () => draw(), say);
  const search = h('input', { type: 'search', placeholder: 'Name, type or rules text, or r:rare mv<=3', autocapitalize: 'none', autocomplete: 'off', spellcheck: false, 'aria-label': 'Search your cards', oninput: () => { query = search.value.toLowerCase(); draw(); } });
  const which = h('select', { 'aria-label': 'Which cards', onchange: () => { show = which.value; draw(); } }, ...[['all', 'All cards'], ['spare', 'Cards to spare'], ['marked', 'Marked for sale']].map(([v, t]) => h('option', { value: v }, t)));
  const clear = btn('Unmark all', () => { for (const n of Object.keys(marks)) delete marks[n]; tidy(); draw(); }, '.quiet');
  const sell = btn('Sell', ask, '.main');

  const sum = () => Object.entries(marks).reduce(([n, g], [c, k]) => [n + k, g + k * worth(c)], [0, 0]);
  function bar() {
    const [n, g] = sum();
    total.textContent = n ? `${cards(n)} marked, ${gold(g)}` : 'Nothing is marked for sale';
    note.textContent = out.town ? '' : 'You can sell in any town.';
    note.hidden = !note.textContent;
    clear.hidden = !n;
    sell.disabled = !n || !out.town;
  }
  function row(n) {
    const count = h('b'), less = h('button', { type: 'button', ariaLabel: `One ${n} less for sale` }, '−'), more = h('button', { type: 'button', ariaLabel: `One ${n} more for sale` }, '+');
    const free = spare(n);
    const set = d => { mark(n, (marks[n] || 0) + d); setSetting(key, marks); hidePreview(); look(); bar(); };
    const li = line(n, save.cards[n], free > 0 ? () => set(1) : null, h('div.sale', null,
      h('small', null, free ? [`${free} to spare`, gold(worth(n)) + (free > 1 ? ' each' : '')].join(' · ') : 'In your decks'),
      free > 0 && h('span.step', { role: 'group', ariaLabel: `${n} for sale` }, less, count, more)));
    const look = () => { const k = marks[n] || 0; count.textContent = k; less.disabled = !k; more.disabled = k >= free; li.classList.toggle('marked', k > 0); };
    less.onclick = () => set(-1);
    more.onclick = () => set(1);
    look();
    return li;
  }
  function draw() {
    hidePreview();
    sift.look(query);
    const l = all().filter(n => (show === 'all' || (show === 'spare' ? spare(n) > 0 : marks[n])) && sift.fits(n, query)).sort(byCost);
    shown.textContent = l.length ? `${cards(l.reduce((a, n) => a + save.cards[n], 0))}, ${l.length.toLocaleString('en')} different` : 'No card is like that.';
    list.replaceChildren(...l.map(row));
    purse.textContent = gold(save.gold);
    bar();
  }
  /** One question for all of them. */
  function ask() {
    const [n, g] = sum(), l = Object.entries(marks), names = l.slice(0, 12).map(([c, k]) => h('li', null, k > 1 ? `${k} × ${c}` : c));
    const d = dialog(h('h2', null, `Sell ${cards(n)} for ${gold(g)}?`), h('ul.plain', null, ...names, l.length > 12 && h('li', null, `and ${l.length - 12} more`)),
      h('div.buttons', null, deliberate(btn('Sell', async () => {
        try { ({ save, out } = await api('adventure/cards', { sell: marks })); } finally { d.close(); }
        for (const c of Object.keys(marks)) delete marks[c];
        tidy();
        sift.again();
        draw();
        toast(`Sold ${cards(n)} for ${gold(g)}`);
      }, '.main')), btn('Cancel', () => d.close(), '.quiet')));
  }
  draw();
  screen(h('div.sheet.wide.collection', null,
    h('header.bar', null, h('h1', null, 'Your cards'), purse, keyed(btn('Back', () => back('/adventure'), '.quiet'), 'escape')),
    h('div.look', null, search, which), wrong, syntaxHelp(q => { search.value = query = q; draw(); search.focus(); }), shown, list,
    h('footer.till', null, h('div', null, total, note), h('div.buttons', null, clear, sell))));
}
