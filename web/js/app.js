// Screens and the way between them.
import { h, api, btn, guard, toast, dialog } from './util.js';
import { fetchFaces, face, cardButton, hidePreview } from './cards.js';
import { deckEditor } from './decks.js';
import { limited } from './limited.js';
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
let config = {};
const drafts = limited(screen, { home: () => home(), duel: (id, back) => toDuel(id, back) });

const home = guard(async () => {
  let me;
  try { me = await api('me'); } catch (e) { if (e.status === 401) { signIn(); return; } throw e; }
  let adv = null;
  if (me.adventure) adv = (await api('adventure')).save;
  screen(h('div.sheet.home', null,
    h('h1', null, 'Mtgweb'),
    h('p', null, `Welcome back, ${me.name}.`),
    me.guest && config.google ? h('p.muted', null, 'You are a guest, known only to this browser. ', h('a', { href: '/auth/google' }, 'Sign up with Google'), ' to keep your progress and play from anywhere.') : null,
    adv && h('p.muted', null, `${adv.wins} wins, ${adv.gold} gold, ${(adv.beaten || []).length} of 5 castles cleared`),
    h('div.menu', null,
      btn('Draft and sealed', () => drafts.lobby(), '.main'),
      btn('Commander cube draft', () => drafts.lobby('commander')),
      btn('Past decks', () => drafts.history()),
      adv && btn(adv.duel ? 'Return to your duel' : 'Continue adventure', () => adv.duel ? toDuel(adv.duel.game, toMap) : toMap()),
      btn(adv ? 'Start a new adventure' : 'Start an adventure', () => { if (!adv || confirm('This replaces your current adventure. Continue?')) return newAdventure(); }),
      btn('Play against a friend', () => lobby(!!adv)),
      ...(me.games || []).filter(g => g !== adv?.duel?.game).slice(0, 5).map(g => btn('Rejoin game ' + g.slice(0, 4), () => toDuel(g, home)))),
    h('div.buttons', null, btn('Change name', () => rename(me.name), '.quiet'), btn(me.guest ? 'Leave this guest' : `Sign out (${me.email})`, async () => {
      if (me.guest && !confirm('Nobody can get back to a guest who leaves. Leave anyway?')) return;
      await api('signout', {});
      await home();
    }, '.quiet')),
  ));
});

function signIn() {
  const name = h('input', { id: 'name', maxLength: 24, required: true, autocomplete: 'nickname' });
  screen(h('form.sheet.home', { onsubmit: guard(async e => { e.preventDefault(); await api('session', { name: name.value }); await home(); }) },
    h('h1', null, 'Mtgweb'),
    h('p', null, 'Draft any set or a Commander cube, or walk a world of five colours and build a deck from what you win.'),
    config.google ? h('a.button.main', { href: '/auth/google' }, 'Continue with Google') : null,
    config.google ? h('p.muted', null, 'Or play as a guest, and sign up later without losing anything.') : null,
    h('label', { htmlFor: 'name' }, 'What should we call you?'), name,
    h('button' + (config.google ? '' : '.main'), { type: 'submit' }, config.google ? 'Play as a guest' : 'Begin'),
    config.google ? null : h('p.muted', null, 'Your progress is kept with this browser. There is no password.')));
  if (!config.google) name.focus();
}

function rename(now, title = 'Change your name') {
  const name = h('input', { id: 'name', maxLength: 24, required: true, value: now, autocomplete: 'nickname' });
  const d = dialog(h('form', { onsubmit: guard(async e => { e.preventDefault(); await api('name', { name: name.value }); d.close(); await home(); }) },
    h('h2', null, title), h('label', { htmlFor: 'name' }, 'What should we call you?'), name, h('div.buttons', null, h('button.main', { type: 'submit' }, 'Save'))));
  name.select();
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

async function deckScreen(back, selling) {
  let { save } = await api('adventure');
  screen(await deckEditor({
    title: 'Deck', owned: save.cards, deck: save.deck, back,
    save: async deck => { save = (await api('adventure/deck', { deck })).save; },
    extra: selling && ((n, ed) => btn(`Sell ${PRICE[face(n).rarity]}`, async () => {
      await ed.store();
      save = (await api('adventure/town', { do: 'sell', card: n })).save;
      ed.own(save.cards);
    }, '.sell')),
  }));
}

guard(async () => {
  config = await api('config');
  const q = new URLSearchParams(location.search);
  history.replaceState(null, '', '/');
  await home();
  if (q.has('welcome')) rename((await api('me')).name, 'Welcome');
  if (q.get('signin') === 'failed') toast('Signing in with Google did not work. Please try again.');
})();
