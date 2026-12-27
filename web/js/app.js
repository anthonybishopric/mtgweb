// Screens and the way between them.
import { h, api, guard, toast } from './util.js';
import { fetchFaces, face, cardButton, costPips, hidePreview, previewOn } from './cards.js';
import { duel } from './duel.js';
import { overworld } from './map.js';

const app = document.getElementById('app');
let cleanup = null;

/** Leaves the current screen and shows another. */
function screen(...kids) {
  cleanup?.();
  cleanup = null;
  hidePreview();
  app.replaceChildren(...kids);
}
const btn = (text, onclick, cls = '') => h('button' + cls, { type: 'button', onclick: guard(onclick) }, text);

const home = guard(async () => {
  let me;
  try { me = await api('me'); } catch (e) { if (e.status === 401) { signIn(); return; } throw e; }
  let adv = null;
  if (me.adventure) adv = (await api('adventure')).save;
  screen(h('div.sheet.home', null,
    h('h1', null, 'Mtgweb'),
    h('p', null, `Welcome back, ${me.name}.`),
    adv && h('p.muted', null, `${adv.wins} wins, ${adv.gold} gold, ${(adv.beaten || []).length} of 5 castles cleared`),
    h('div.menu', null,
      adv && btn(adv.duel ? 'Return to your duel' : 'Continue adventure', () => adv.duel ? toDuel(adv.duel.game, toMap) : toMap(), '.main'),
      btn(adv ? 'Start a new adventure' : 'Start an adventure', () => { if (!adv || confirm('This replaces your current adventure. Continue?')) return newAdventure(); }, adv ? '' : '.main'),
      btn('Play against a friend', () => lobby(!!adv)),
      ...(me.games || []).filter(g => g !== adv?.duel?.game).slice(0, 5).map(g => btn('Rejoin game ' + g.slice(0, 4), () => toDuel(g, home)))),
  ));
});

function signIn() {
  const name = h('input', { id: 'name', maxLength: 24, required: true, autocomplete: 'nickname' });
  screen(h('form.sheet.home', { onsubmit: guard(async e => { e.preventDefault(); await api('session', { name: name.value }); await home(); }) },
    h('h1', null, 'Mtgweb'),
    h('p', null, 'Walk a world of five colours, duel what you meet, and build a deck from what you win.'),
    h('label', { htmlFor: 'name' }, 'What should we call you?'), name,
    h('button.main', { type: 'submit' }, 'Begin'),
    h('p.muted', null, 'Your progress is kept with this browser. There is no password.')));
  name.focus();
}

const COLORS = { White: 'w', Blue: 'u', Black: 'b', Red: 'r', Green: 'g' };
const PLANS = {
  White: 'Small creatures that work together', Blue: 'Flyers, tricks and countermagic', Black: 'Removal, and value from the graveyard',
  Red: 'Burn and quick attacks', Green: 'The biggest creatures on the board',
};

function starterPicker(decks, onpick) {
  const cards = Object.keys(decks).map((c, i) => h('label.starter.' + COLORS[c], null,
    h('input', { type: 'radio', name: 'starter', value: c, checked: i === 0, onchange: () => onpick(c) }), h('b', null, c), h('span', null, PLANS[c])));
  onpick(Object.keys(decks)[0]);
  return h('div.starters', null, ...cards);
}

async function newAdventure() {
  const { decks, heroes } = await api('starters');
  let starter, hero = heroes.find(x => x === 'human_f') || heroes[0];
  const sel = h('select', { id: 'hero', onchange: () => { hero = sel.value; } }, ...heroes.map(x => {
    const [race, sex] = x.split('_');
    return h('option', { value: x, selected: x === hero }, `${race[0].toUpperCase()}${race.slice(1)} (${sex === 'f' ? 'female' : 'male'})`);
  }));
  const picker = starterPicker(decks, c => { starter = c; });
  screen(h('div.sheet', null, h('h1', null, 'New adventure'), h('h2', null, 'Starting deck'), picker, h('label', { htmlFor: 'hero' }, 'Your hero'), sel,
    h('div.buttons', null, btn('Set out', async () => { await api('adventure/new', { starter, hero }); await toMap(); }, '.main'), btn('Back', home, '.quiet'))));
}

async function toMap() {
  screen(h('p.loading', null, 'Unfolding the map…'));
  cleanup = await overworld(app, { onDuel: id => toDuel(id, toMap), onTown: guard(town), onDeck: guard(() => deckScreen(toMap)), onMenu: home });
}

function toDuel(id, back) {
  screen();
  cleanup = duel(app, id, { onLeave: guard(back) });
}

async function lobby(hasDeck) {
  const { decks } = await api('starters');
  const names = [...(hasDeck ? [['adventure', 'Your adventure deck']] : []), ...Object.keys(decks).map(c => [c, c + ' starter'])];
  const deck = h('select', { id: 'deck' }, ...names.map(([v, t]) => h('option', { value: v }, t)));
  const code = h('input.code', { id: 'code', maxLength: 6, autocomplete: 'off', placeholder: 'ABC123' });
  const made = h('p');
  let timer = null;
  screen(h('div.sheet', null, h('h1', null, 'Play against a friend'),
    h('label', { htmlFor: 'deck' }, 'Your deck'), deck,
    h('h2', null, 'Host'), h('p.muted', null, 'You get a code. Give it to your friend, and the game starts when they join.'),
    btn('Get a code', async () => {
      clearInterval(timer);
      const r = await api('lobby', { deck: deck.value });
      made.replaceChildren('Your code is ', h('b.code', null, r.code), '. Waiting for your friend…');
      timer = setInterval(async () => {
        try {
          const { game } = await api('lobby/' + r.code);
          if (game && game !== 'starting') toDuel(game, home);
        } catch (e) { clearInterval(timer); made.textContent = e.message; }
      }, 1500);
    }), made,
    h('h2', null, 'Join'), h('label', { htmlFor: 'code' }, 'Your friend’s code'), h('div.buttons', null, code,
      btn('Join', async () => { const { game } = await api('lobby/join', { code: code.value, deck: deck.value }); toDuel(game, home); }, '.main')),
    h('div.buttons', null, btn('Back', home, '.quiet'))));
  cleanup = () => clearInterval(timer);
}

// ---- towns

async function town(place) {
  const act = async body => draw(await api('adventure/town', body));
  async function draw({ save, out }) {
    await fetchFaces(out.shop.map(w => w.card));
    screen(h('div.sheet.wide', null,
      h('header.bar', null, h('h1', null, out.place.name), h('span', null, `${save.gold} gold · ${save.life}/${save.max} life`)),
      h('div.buttons', null,
        btn('Leave', toMap, '.main'),
        save.life < save.max && btn('Rest at the inn, 15 gold', () => act({ do: 'rest' })),
        btn('Deck and collection', () => deckScreen(() => town(place), true))),
      h('h2', null, 'For sale'),
      h('div.grid.shop', null, ...out.shop.map((w, i) => {
        const b = cardButton(w.card, { disabled: w.sold || w.price > save.gold, onclick: guard(async () => { await act({ do: 'buy', slot: i }); toast(`Bought ${w.card}`); }) });
        return h('div.ware', null, b, h('span' + (w.price > save.gold ? '.dear' : ''), null, w.sold ? 'Sold' : `${w.price} gold`));
      })),
      h('p.muted', null, 'The stock changes after every third win.')));
  }
  await act({ do: 'look' });
}

// ---- decks

const PRICE = { L: 0, C: 4, U: 13, R: 46, M: 106 };
const BASICS = ['Plains', 'Island', 'Swamp', 'Mountain', 'Forest'];

async function deckScreen(back, selling) {
  let { save } = await api('adventure');
  let deck = count(save.deck);
  await fetchFaces([...Object.keys(save.cards), ...save.deck, ...BASICS]);
  let query = '', dirty = false;
  const search = h('input', { type: 'search', placeholder: 'Name, type or rules text', 'aria-label': 'Search your collection', oninput: () => { query = search.value.toLowerCase(); draw(); } });
  const left = h('ul.cards'), right = h('ul.cards'), size = h('b'), curve = h('div.curve'), spare = h('h2');
  const byCost = (a, b) => (face(a).cmc - face(b).cmc) || a.localeCompare(b);
  const line = (name, n, onclick, extra) => {
    const f = face(name);
    const b = h('button', { type: 'button', onclick }, h('span.n', null, String(n)), h('span.nm', null, name), f.pt ? h('small', null, f.pt) : null, costPips(f.cost));
    b.classList.add('r-' + (f.rarity || 'C'));
    previewOn(b, () => f);
    return h('li', null, b, extra);
  };
  function draw() {
    const total = sum(deck);
    size.textContent = total + ' cards';
    size.className = total < 40 ? 'dear' : '';
    const lands = Object.entries(deck).filter(([n]) => face(n).types.includes('Land'));
    const costs = [0, 0, 0, 0, 0, 0, 0];
    for (const [n, k] of Object.entries(deck)) if (!face(n).types.includes('Land')) costs[Math.min(6, face(n).cmc)] += k;
    const top = Math.max(...costs, 1);
    curve.replaceChildren(...costs.map((n, i) => h('span', { title: `${n} cards of cost ${i}${i === 6 ? ' or more' : ''}` }, h('i', { style: `height:${n / top * 44}px` }), `${i}${i === 6 ? '+' : ''}`)), h('span.lands', null, `${lands.reduce((a, [, k]) => a + k, 0)} lands`));
    left.replaceChildren(...Object.keys(deck).sort(byCost).map(n => line(n, deck[n], () => { if (!--deck[n]) delete deck[n]; dirty = true; hidePreview(); draw(); })));
    const free = Object.keys(save.cards).map(n => [n, save.cards[n] - (deck[n] || 0)])
      .filter(([n, k]) => k > 0 && !BASICS.includes(n) && (!query || (n + face(n).types + face(n).text).toLowerCase().includes(query)));
    spare.textContent = `Collection (${free.reduce((a, [, k]) => a + k, 0)} spare)`;
    right.replaceChildren(...(query ? [] : BASICS.map(n => line(n, '∞', () => add(n)))), ...free.sort((a, b) => byCost(a[0], b[0])).map(([n, k]) => line(n, k, () => add(n),
      selling && btn(`Sell ${PRICE[face(n).rarity]}`, async () => {
        if (dirty) await store();
        save = (await api('adventure/town', { do: 'sell', card: n })).save;
        draw();
      }, '.sell'))));
  }
  function add(n) { deck[n] = (deck[n] || 0) + 1; dirty = true; hidePreview(); draw(); }
  async function store() {
    save = (await api('adventure/deck', { deck: Object.entries(deck).flatMap(([n, k]) => Array(k).fill(n)) })).save;
    dirty = false;
  }
  screen(h('div.sheet.wide.decks', null,
    h('header.bar', null, h('h1', null, 'Deck'), h('div.buttons', null, btn('Save and close', async () => { await store(); await back(); }, '.main'), btn('Close without saving', () => { if (!dirty || confirm('Discard your changes?')) return back(); }, '.quiet'))),
    h('div.cols', null, h('section', null, h('h2', null, 'In your deck, ', size), curve, left), h('section', null, spare, search, right))));
  draw();
}
const count = l => l.reduce((m, c) => { m[c] = (m[c] || 0) + 1; return m; }, {});
const sum = m => Object.values(m).reduce((a, b) => a + b, 0);

home();
