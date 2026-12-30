// The screens, and the addresses they are at.
import { h, api, btn, guard, toast, dialog } from './util.js';
import { fetchFaces, face, cardButton } from './cards.js';
import { deckEditor } from './decks.js';
import { limited } from './limited.js';
import { brews } from './brews.js';
import { friend, newLobby } from './friend.js';
import { pod } from './pod.js';
import { account } from './account.js';
import { avatar } from './avatar.js';
import { duel } from './duel.js';
import { overworld } from './map.js';
import { start, render, go, leave, here } from './router.js';

let config = {};

async function home({ screen }) {
  const me = await api('me');
  let adv = null;
  if (me.adventure) adv = (await api('adventure')).save;
  screen(h('div.sheet.home', null,
    h('h1', null, 'Darksteel Forge'),
    h('button.hello', { type: 'button', title: 'Your account', onclick: guard(() => go('/account')) }, avatar(me.avatar, me.name), h('span', null, `Welcome back, ${me.name}.`, h('small', null, 'Your account'))),
    me.guest && config.google ? h('p.muted', null, 'You are a guest, known only to this browser. ', h('a', { href: '/auth/google' }, 'Sign up with Google'), ' to keep your progress and play from anywhere.') : null,
    adv && h('p.muted', null, `${adv.wins} wins, ${adv.gold} gold, ${(adv.beaten || []).length} of 5 castles cleared`),
    h('div.menu', null,
      btn('Draft and sealed', () => go('/draft'), '.main'),
      btn('Commander cube draft', () => go('/commander')),
      btn('Constructed Commander', () => go('/constructed')),
      btn('60-card constructed', () => go('/sixty')),
      btn('Past drafts', () => go('/decks')),
      adv && btn(adv.duel ? 'Return to your duel' : 'Continue adventure', () => go('/adventure')),
      btn(adv ? 'Start a new adventure' : 'Start an adventure', () => go('/adventure/new')),
      btn('Play with friends', () => go('/friend')),
      ...(me.games || []).filter(g => g !== adv?.duel?.game).slice(0, 5).map(g => btn('Rejoin game ' + g.slice(0, 4), () => go('/game/' + g)))),
  ));
}

// Google sends people back to the first page, so this remembers what they came for.
const AFTER = 'mtgweb.after';

function signIn({ screen }) {
  const name = h('input', { id: 'name', maxLength: 24, required: true, autocomplete: 'nickname' });
  screen(h('form.sheet.home', { onsubmit: guard(async e => { e.preventDefault(); await api('session', { name: name.value }); await render(); }) },
    h('h1', null, 'Darksteel Forge'),
    location.pathname.startsWith('/friend/') && h('p', null, h('b', null, 'A friend has invited you to a game.')),
    h('p', null, 'Draft any set or a Commander cube, bring your own deck for Commander or of 60 cards, or walk a world of five colours and build a deck from what you win.'),
    config.google ? h('a.button.main', { href: '/auth/google', onclick: () => { try { sessionStorage.setItem(AFTER, location.pathname); } catch { /* private window */ } } }, 'Continue with Google') : null,
    config.google ? h('p.muted', null, 'Or play as a guest, and sign up later without losing anything.') : null,
    h('label', { htmlFor: 'name' }, 'What should we call you?'), name,
    h('button' + (config.google ? '' : '.main'), { type: 'submit' }, config.google ? 'Play as a guest' : 'Begin'),
    config.google ? null : h('p.muted', null, 'Your progress is kept with this browser. There is no password.')));
  if (!config.google) name.focus();
}

function rename(now, title = 'Change your name') {
  const name = h('input', { id: 'name', maxLength: 24, required: true, value: now, autocomplete: 'nickname' });
  const d = dialog(h('form', { onsubmit: guard(async e => { e.preventDefault(); await api('name', { name: name.value }); d.close(); await render(); }) },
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

async function newAdventure({ screen }) {
  const [{ decks, heroes }, me] = await Promise.all([api('starters'), api('me')]);
  let starter, hero = heroes.find(x => x === 'human_f') || heroes[0];
  const sel = h('select', { id: 'hero', onchange: () => { hero = sel.value; } }, ...heroes.map(x => {
    const [race, sex] = x.split('_');
    return h('option', { value: x, selected: x === hero }, `${race[0].toUpperCase()}${race.slice(1)} (${sex === 'f' ? 'female' : 'male'})`);
  }));
  const picker = starterPicker(decks, c => { starter = c; });
  screen(h('div.sheet', null, h('h1', null, 'New adventure'), h('h2', null, 'Starting deck'), picker, h('label', { htmlFor: 'hero' }, 'Your hero'), sel,
    h('div.buttons', null, btn('Set out', async () => {
      if (me.adventure && !confirm('This replaces your current adventure. Continue?')) return;
      await api('adventure/new', { starter, hero });
      await go('/adventure', { replace: true });
    }, '.main'), btn('Back', () => leave('/'), '.quiet'))));
}

async function map({ screen, onLeave }) {
  const box = h('div.whole', null, h('p.loading', null, 'Unfolding the map…'));
  screen(box);
  const { save } = await api('adventure');
  if (save.duel) { await go('/game/' + save.duel.game, { replace: true, back: '/adventure' }); return; } // it has to be finished first
  onLeave(await overworld(box, { onDuel: id => go('/game/' + id, { back: '/adventure' }), onTown: () => go('/adventure/town'), onDeck: () => go('/adventure/deck'), onMenu: () => leave('/') }));
}

function game({ screen, onLeave }, id) {
  const box = h('div.whole');
  screen(box);
  onLeave(duel(box, id, { onLeave: guard(() => leave(here().back || '/')) }));
}

// ---- towns

async function town({ screen, title }) {
  const act = async body => draw(await api('adventure/town', body));
  async function draw({ save, out }) {
    await fetchFaces(out.shop.map(w => w.card));
    title(out.place.name);
    screen(h('div.sheet.wide', null,
      h('header.bar', null, h('h1', null, out.place.name), h('span', null, `${save.gold} gold · ${save.life}/${save.max} life`)),
      h('div.buttons', null,
        btn('Leave', () => leave('/adventure'), '.main'),
        save.life < save.max && btn('Rest at the inn, 15 gold', () => act({ do: 'rest' })),
        btn('Deck and collection', () => go('/adventure/town/deck'))),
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

async function deckScreen({ screen }, up, selling) {
  let { save } = await api('adventure');
  screen(await deckEditor({
    title: 'Deck', owned: save.cards, deck: save.deck, back: () => leave(up),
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
  try {
    const after = sessionStorage.getItem(AFTER);
    sessionStorage.removeItem(AFTER);
    if (after && location.pathname === '/') history.replaceState(history.state, '', after);
  } catch { /* private window */ }
  const drafts = f => (page, ...a) => limited(page)[f](...a);
  const built = (f, ...with_) => (page, ...a) => brews(page)[f](...with_, ...a);
  await start([
    { path: /^\/$/, show: home },
    { path: /^\/(draft|sealed|commander)$/, show: drafts('lobby'), title: 'New draft' },
    { path: /^\/decks$/, show: drafts('history'), title: 'Past drafts' },
    { path: /^\/deck\/([\w-]+)$/, show: drafts('deck'), title: 'Deck', up: '/decks' },
    { path: /^\/event\/([\w-]+)$/, show: drafts('open'), title: 'Draft' },
    { path: /^\/event\/([\w-]+)\/deck$/, show: drafts('edit'), title: 'Your deck' },
    { path: /^\/pod\/([\w-]+)$/, show: pod, title: 'Draft with friends' },
    { path: /^\/constructed$/, show: built('list', ''), title: 'Constructed Commander' },
    { path: /^\/sixty$/, show: built('list', 'sixty'), title: '60-card constructed' },
    { path: /^\/sixty\/import$/, show: built('add', 'sixty'), title: 'Import a deck', up: '/sixty' },
    { path: /^\/constructed\/import$/, show: built('add', ''), title: 'Import a deck', up: '/constructed' },
    { path: /^\/constructed\/([\w-]+)$/, show: built('open'), title: 'Deck', up: '/constructed' },
    { path: /^\/constructed\/([\w-]+)\/edit$/, show: built('edit'), title: 'Edit deck', up: '/constructed' },
    { path: /^\/game\/([\w-]+)$/, show: game, title: 'Duel' },
    { path: /^\/account$/, show: page => account(page, config), title: 'Your account' },
    { path: /^\/friend$/, show: newLobby, title: 'Play with friends' },
    { path: /^\/friend\/(\w+)$/, show: friend, title: 'Play with friends' },
    { path: /^\/adventure$/, show: map, title: 'Adventure' },
    { path: /^\/adventure\/new$/, show: newAdventure, title: 'New adventure' },
    { path: /^\/adventure\/deck$/, show: page => deckScreen(page, '/adventure'), title: 'Deck' },
    { path: /^\/adventure\/town$/, show: town, title: 'Town', up: '/adventure' },
    { path: /^\/adventure\/town\/deck$/, show: page => deckScreen(page, '/adventure/town', true), title: 'Deck', up: '/adventure' },
  ], signIn);
  if (q.has('welcome')) rename((await api('me')).name, 'Welcome');
  if (q.get('signin') === 'failed') toast('Signing in with Google did not work. Please try again.');
})();
