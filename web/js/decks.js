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
 * find: for decks of any cards there are, instead of owned. It has what is known of the cards, search(text, colors),
 * which gives cards to choose from, the name of the deck, and missing: names of cards that it should have but that
 * are not here. Such a deck may be saved unfinished, and save gets the name and what is missing too. Without
 * command it is one with up to four of each card, and size is the least it has.
 */
export async function deckEditor({ title, owned = {}, find, deck: names, save, back, tools, extra, size: want = 40, exact, command, art = {}, saveText = 'Save and close' }) {
  let deck = count(names), query = '', dirty = false;
  let leads = command ? [...command.leads] : [];
  const LANDS = command ? [...BASICS, 'Wastes'] : BASICS;
  await fetchFaces([...Object.keys(owned), ...names, ...leads.map(l => l.name), ...LANDS]);
  const search = h('input', { type: 'search', placeholder: 'Name, type or rules text', 'aria-label': find ? 'Search all cards' : 'Search your cards', oninput: () => { query = search.value.toLowerCase(); draw(); } });
  const left = h('ul.cards'), right = h('ul.cards'), size = h('b'), bars = h('div'), spare = h('h2');
  const add = n => {
    if (find && most(n) && (deck[n] || 0) >= most(n)) { toast(`A deck may have only ${most(n) > 1 ? most(n) : 'one'} of ${n}`); return; }
    deck[n] = (deck[n] || 0) + 1; changed();
  };
  const drop = n => { if (!--deck[n]) delete deck[n]; changed(); };
  const changed = () => { dirty = true; hidePreview(); draw(); };
  const store = async () => { await save(flat(deck), leads, find && { name: name.value, missing }); dirty = false; };

  // Commanders. The server has the last word on which can lead together.
  const chief = h('div.command');
  const known = n => (command || find).cards[n];
  const most = n => !command && known(n).most === 1 ? 4 : known(n).most;
  const identity = () => command ? leads.reduce((c, l) => c | known(l.name).identity | (l.color || 0), 0) : Object.keys(deck).reduce((c, n) => c | (known(n).identity || 0), 0);
  const bits = c => [1, 2, 4, 8, 16].filter(b => c & b).length;
  const free = c => c.partner === '*' || bits(c.identity || 0) < 2;
  const DOCTOR = 'the Doctor'; // what a Doctor's companion has for a partner
  const pair = (a, b) => find ? strict(a, b) : easy(a, b);
  const strict = (a, b) => a.name !== b.name && (a.leads === 2 || b.leads === 2 ? a.leads !== b.leads && /Choose a Background/.test((a.kw || '') + (b.kw || ''))
    : a.partner === DOCTOR || b.partner === DOCTOR ? !!(a.partner === DOCTOR && b.doctor || b.partner === DOCTOR && a.doctor) : !!a.partner && (a.partner === b.partner || a.partner === b.name));
  const easy = (a, b) => a.leads + b.leads < 4 && (a.leads === 2 ? free(b) : b.leads === 2 ? free(a) : a.partner === DOCTOR && b.doctor || b.partner === DOCTOR && a.doctor || a.partner && a.partner !== DOCTOR && (a.partner === b.name || a.partner === b.partner) || free(a) && free(b));
  const lead = n => { // beside the one there is, if they can be partners; otherwise in its place
    const with_ = leads.length === 1 && pair(known(leads[0].name), known(n)) ? leads : [];
    if (find) leads.filter(l => !with_.includes(l)).forEach(l => { deck[l.name] = 1; });
    leads = [...with_, { name: n, color: known(n).chooses ? 1 : 0 }];
    if (deck[n] && !--deck[n]) delete deck[n];
    changed();
  };
  const unlead = n => { leads = leads.filter(l => l.name !== n); if (find) deck[n] = 1; changed(); };
  const basicOk = n => !command || n === 'Wastes' || !BASICS.includes(n) || !!(identity() & 1 << BASICS.indexOf(n));
  const star = n => command && known(n)?.leads ? h('button.star', { type: 'button', title: `Make ${n} your commander`, 'aria-label': `Make ${n} your commander`, onclick: () => lead(n) }, '★') : null;
  function drawChief() {
    const colors = COLORS.filter((_, i) => identity() & 1 << i);
    const stray = find ? [] : Object.keys(deck).filter(n => !basicOk(n));
    chief.replaceChildren(h('h2', null, leads.length > 1 ? 'Your commanders' : 'Your commander'),
      h('ul.cards', null, ...leads.map(l => line(l.name, 1, () => unlead(l.name), known(l.name).chooses ? h('select', { 'aria-label': `Color of ${l.name}`, onchange: e => { l.color = +e.target.value; changed(); } },
        ...COLORS.map((c, i) => h('option', { value: 1 << i, selected: l.color === 1 << i }, c))) : null, art[l.name]))),
      h('p.muted', null, leads.length ? `Basic lands: ${colors.join(', ') || 'Wastes only'}.` : 'Click the ★ beside a legendary creature to choose it.'),
      ...(stray.length ? [h('p.dear', null, `Not of your commander’s colors: ${stray.join(', ')}`)] : []));
  }
  // For a deck of any cards: what is to be fixed, and what to fix it with.
  const name = h('input', { value: find?.name || '', maxLength: 60, 'aria-label': 'Name of the deck', oninput: () => { dirty = true; } });
  const faults = h('div.faults');
  let missing = find?.missing || [], hits = [], asked = 0, timer = null, sought = '';
  const listed = l => l.slice(0, 12).join(', ') + (l.length > 12 ? ` and ${l.length - 12} more` : '');
  function drawFaults() {
    const short = want - sum(deck) - leads.length, all = Object.keys(deck);
    const stray = leads.length ? all.filter(n => (known(n).identity || 0) & ~identity()) : [];
    const twice = all.filter(n => most(n) && deck[n] > most(n));
    const out = [...all, ...leads.map(l => l.name)].filter(n => known(n).banned);
    const fault = (text, does, f) => h('li', null, h('span', null, text), does && btn(does, f));
    faults.replaceChildren(h('ul', null, ...[
      missing.length && fault(`${missing.length > 1 ? 'These cards are' : 'This card is'} not here yet, so choose something else instead: ${listed(missing)}`, 'Dismiss', () => { missing = []; changed(); }),
      command && !leads.length && fault('Choose a commander: click the ★ beside a legendary creature.'),
      stray.length && fault(`Not of your commander’s colors: ${listed(stray)}`, 'Take out', () => { stray.forEach(n => delete deck[n]); changed(); }),
      twice.length && fault(`Too many of ${listed(twice)}`, 'Take out the extras', () => { twice.forEach(n => { deck[n] = most(n); }); changed(); }),
      short > 0 && fault(`${short} card${short > 1 ? 's' : ''} to add.`, leads.length > 0 && 'Fill up for me', fill),
      command && short < 0 && fault(`${-short} card${short < -1 ? 's' : ''} too many.`),
      command && out.length && fault(`Banned in Commander, though you can play it here: ${listed(out)}`),
    ].filter(Boolean)));
    if (!faults.querySelector('li')) faults.replaceChildren(h('p.good', null, 'This deck is ready to play.'));
  }
  /** Adds basic lands until there are enough, and what others play in these colors: every other card is a creature. */
  async function fill() {
    const own = BASICS.filter((_, i) => identity() & 1 << i), basics = own.length ? own : ['Wastes'];
    const seen = Object.keys(deck).concat(leads.map(l => l.name)), have = new Set(seen);
    const lands = Object.entries(deck).reduce((n, [x, k]) => n + (known(x).types.includes('Land') ? k : 0), 0);
    const room = () => want - sum(deck) - leads.length;
    for (let i = Math.min(room(), Math.max(0, 37 - lands)); i > 0; i--) { const n = basics[i % basics.length]; deck[n] = (deck[n] || 0) + 1; }
    while (room() > 0) {
      const [bodies, rest] = await Promise.all(['creature', ''].map(q => find.search(q, identity(), seen)));
      if (!bodies.length && !rest.length) break;
      learnCards(bodies.concat(rest));
      seen.push(...bodies.concat(rest).map(c => c.name));
      const fit = c => !c.banned && !c.types.includes('Land') && c.avoid !== 2;
      const lists = [bodies.filter(c => fit(c) && c.types.includes('Creature')), rest.filter(c => fit(c) && !c.types.includes('Creature'))];
      for (let i = 0; room() > 0 && lists.some(l => l.length); i++) {
        const c = lists[i % 2].shift();
        if (c && !have.has(c.name)) { have.add(c.name); deck[c.name] = 1; }
      }
    }
    await fetchFaces(Object.keys(deck));
    changed();
  }
  const learnCards = l => l.forEach(c => { (command || find).cards[c.name] = c; });
  /** Looks for cards again if the words or the colors have changed. */
  function seek() {
    const colors = command ? leads.length ? identity() : null : query ? null : identity() || null, key = query + '|' + colors;
    if (key === sought) return;
    sought = key;
    clearTimeout(timer);
    const turn = ++asked;
    timer = setTimeout(async () => {
      try {
        const l = await find.search(query, colors);
        await fetchFaces(l.map(c => c.name));
        if (turn !== asked) return;
        learnCards(l);
        hits = l.map(c => c.name);
        draw();
      } catch (e) { sought = ''; toast(e.message); }
    }, query ? 250 : 0);
  }
  const more = { set: (l, c) => { deck = count(l); if (command) leads = c || []; changed(); }, store: async () => { if (dirty) await store(); }, own: o => { owned = o; draw(); } };
  function draw() {
    const total = sum(deck);
    if (find) { drawFaults(); seek(); }
    size.textContent = find ? command || total < want ? `${total + leads.length} of ${want} cards` : `${total} cards` : exact ? `${total} of ${want} cards` : total + ' cards';
    size.className = (find && command ? total + leads.length !== want : total < want || exact && total > want) ? 'dear' : '';
    if (command) drawChief();
    bars.replaceChildren(curve(deck));
    left.replaceChildren(...Object.keys(deck).sort(byCost).map(n => line(n, deck[n], () => drop(n), command && star(n), art[n])));
    const free = Object.keys(owned).map(n => [n, owned[n] - (deck[n] || 0) - leads.filter(l => l.name === n).length])
      .filter(([n, k]) => k > 0 && !LANDS.includes(n) && (!query || (n + face(n).types + face(n).text).toLowerCase().includes(query)));
    const lands = LANDS.filter(basicOk);
    if (find) {
      const spares = hits.filter(n => (!most(n) || (deck[n] || 0) < most(n)) && !LANDS.includes(n) && !leads.some(l => l.name === n));
      spare.textContent = query ? 'Cards found' : leads.length || !command && identity() ? 'Popular in your colors' : 'Popular cards';
      right.replaceChildren(...(query ? [] : lands.map(n => line(n, '+', () => add(n), null, art[n]))), ...spares.map(n => line(n, '+', () => add(n), star(n))),
        ...(query && !spares.length ? [h('li.muted', null, 'Nothing found. Try part of a name, a type such as “instant”, or words from the rules text.')] : []));
      return;
    }
    spare.textContent = `Not in your deck (${free.reduce((a, [, k]) => a + k, 0)})`;
    right.replaceChildren(...(query ? [] : lands.map(n => line(n, '∞', () => add(n), null, art[n]))), ...free.sort((a, b) => byCost(a[0], b[0])).map(([n, k]) => line(n, k, () => add(n), command ? star(n) : extra?.(n, more), art[n])));
  }
  draw();
  const page = h('div.sheet.wide.decks', null,
    h('header.bar', null, h('h1', null, title), h('div.buttons', null, ...(tools?.(more) || []),
      btn(saveText, async () => {
        if (!find && sum(deck) < want || !find && exact && sum(deck) > want) { toast(`A deck needs ${exact ? 'exactly' : 'at least'} ${want} cards`); return; }
        if (command && !leads.length && !find) { toast('Choose a commander'); return; }
        await store(); await back(true);
      }, '.main'),
      btn('Close without saving', () => { if (!dirty || confirm('Discard your changes?')) { dirty = false; return back(false); } }, '.quiet'))),
    h('div.cols', null, h('section', null, find && h('label', null, 'Name', name), find && faults, command && chief, h('h2', null, 'In your deck, ', size), bars, left), h('section', null, spare, search, right)));
  page.unsaved = () => dirty; // see router.js
  return page;
}
