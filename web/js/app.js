// The screens, and the addresses they are at.
import { h, api, btn, guard, toast, dialog, ago } from './util.js';
import { fetchFaces, face, cardButton, symbols } from './cards.js';
import { deckEditor } from './decks.js';
import { limited } from './limited.js';
import { brews } from './brews.js';
import { friend, newLobby, draftFriends } from './friend.js';
import { pod } from './pod.js';
import { mark } from './standings.js';
import { account } from './account.js';
import { avatar } from './avatar.js';
import { admin, adminDraft, adminBrew } from './admin.js';
import { quitGame, quitLobby, quitPod, withQuit } from './quit.js';
import { duel } from './duel.js';
import { overworld } from './map.js';
import { dungeon } from './dungeon.js';
import { start, render, go, leave, here } from './router.js';

let config = {};

const brand = () => h('h1.brand', null, h('img', { src: '/favicon.png', alt: '', width: 96, height: 96, draggable: false }), h('span', null, 'Darksteel Forge'));

const shortly = l => l.map(n => n.split(',')[0]).join(' and ');

/** When a game that is not longplay goes away, if that is soon. */
const fades = t => { const left = 24 - (Date.now() - new Date(t)) / 3600e3; return left < 12 && `gone in ${left < 1 ? 'less than an hour' : `${Math.floor(left)} h`} unless played`; };

/** What is under way: games, drafts, and lobbies for long games. Those that wait for the player come first, and only they are gold. */
function underway(games, tables, item) {
  const all = [...games.map(g => ({ mine: !!g.mine && !g.computer && !g.out, draw: cls => gameLine(g, item, cls) })), ...tables.map(t => ({ mine: !!t.mine, draw: cls => tableLine(t, item, cls) }))]
    .sort((a, b) => b.mine - a.mine);
  if (!all.length) return [];
  const cut = Math.max(5, all.filter(x => x.mine).length), one = x => x.draw(x.mine ? '.main' : ''), menu = h('div.menu.underway', null, ...all.slice(0, cut).map(one));
  if (all.length > cut) {
    const more = btn(`${all.length - cut} more`, () => more.replaceWith(...all.slice(cut).map(one)), '.quiet');
    menu.append(more);
  }
  return [h('h2', null, 'In progress'), menu];
}

function gameLine(g, item, cls) {
  const foe = f => f.name + (f.leads ? ` (${shortly(f.leads)})` : ''), l = new Intl.ListFormat('en');
  const what = [g.long && 'Longplay', g.for === 'pod' && 'Tournament', g.leads && `You play ${shortly(g.leads)}`, g.turn ? `Turn ${g.turn}` : 'Just started',
    g.out ? 'You are out' : g.computer ? '' : g.mine ? 'Your move' : `Waiting for ${g.waits}`, ago(g.updated), !g.long && fades(g.updated)].filter(Boolean).join(' · ');
  const name = `${g.what} ${g.computer ? 'against' : 'with'} ${l.format(g.foes.map(foe))}`;
  // One of a tournament is not canceled alone, but the draft it belongs to is.
  return withQuit(item(name, g.for === 'pod' || g.for === 'event' ? [mark(g.solo), ' · ' + what] : what, () => go('/game/' + g.id), cls), name, () => g.for === 'pod' ? quitPod(g.pod, g.with || [], 'play') : quitGame(g.id, g.computer ? [] : g.foes.map(f => f.name)), render);
}

/** A draft, or a lobby. */
function tableLine(t, item, cls) {
  if (t.t === 'done') return item(t.with.length ? `${t.what} with ${new Intl.ListFormat('en').format(t.with)}` : t.what, [mark(t.solo), ' · Complete · See the results'], () => go('/deck/' + t.id), cls);
  const what = () => {
    if (t.t === 'lobby') return [t.mine ? 'Say that you are ready' : 'You are ready', `${t.ready} of ${t.with.length + 1} ready`, 'not started yet'];
    switch (t.stage) {
      case 'draft': return [t.long && 'Longplay', !t.mine ? 'No pack for you at the moment' : t.packs ? `${t.packs} pack${t.packs > 1 ? 's' : ''} to pick from` : 'Your pick'];
      case 'build': return [t.long && 'Longplay', 'Build your deck'];
      case 'wait': return [t.long && 'Longplay', `Waiting for the others to finish round ${t.round}`];
      default: return [t.long && 'Longplay', `Round ${t.round}: ${t.mine ? 'play' : 'waiting for'} ${t.foe}`];
    }
  };
  const l = new Intl.ListFormat('en');
  const name = t.t === 'lobby' && !t.with.length ? t.what.replace(/ with Friends$/, '') : t.t === 'lobby' ? t.what.replace(/Friends$/, l.format(t.with)) : t.with.length ? `${t.what} with ${l.format(t.with)}` : t.what;
  const text = what().filter(Boolean).join(' · ');
  return withQuit(item(name, t.t === 'lobby' ? text : [mark(t.solo), ' · ' + text], () => go((t.t === 'lobby' ? '/friend/' : '/pod/') + t.id), cls), name,
    () => t.t === 'lobby' ? quitLobby(t.id, t.with) : quitPod(t.id, t.with, t.stage), render);
}

async function home({ screen }) {
  const me = await api('me');
  const [games, open] = await Promise.all([me.games?.length ? api('games') : [], api('waiting')]);
  const adv = me.adventure ? (await api('adventure')).save : null;
  const item = (name, what, f, cls) => { const b = btn(name, f, cls); b.append(h('small', null, ...[what].flat())); return b; };
  screen(h('div.sheet.home', null,
    brand(),
    h('button.hello', { type: 'button', title: 'Your account', onclick: guard(() => go('/account')) }, avatar(me.avatar, me.name), h('span', null, `Welcome back, ${me.name}.`, h('small', null, 'Your account'))),
    me.guest && config.google ? h('p.muted', null, 'You are a guest, known only to this browser. ', h('a', { href: '/auth/google' }, 'Sign up with Google'), ' to keep your progress and play from anywhere.') : null,
    ...underway(games.filter(g => g.id !== adv?.duel?.game), open, item),
    h('h2', null, 'With friends'),
    h('div.menu', null,
      item('Draft with friends', 'Up to 8 players draft a set or a cube, then play a tournament. The computer fills empty seats.', draftFriends),
      item('Play a game with friends', 'A one-off game for 2 to 4, with Commander, 60-card or drafted decks.', () => go('/friend'))),
    h('h2', null, 'On your own'),
    h('div.menu', null,
      item('Draft and sealed', 'Any set, against seven computer players.', () => go('/draft')),
      item('Commander cube draft', 'Draft a Commander deck from a cube.', () => go('/commander')),
      item('Constructed Commander', 'Your own decks and precons, against the computer.', () => go('/constructed')),
      item('60-card constructed', 'Your own and tournament decks, against the computer.', () => go('/sixty'))),
    // Only for the admin until it is ready; the server keeps others out.
    ...(me.adventurer ? [h('h2', null, 'Adventure'), h('div.menu', null,
      adv && item('Continue your adventure', `${adv.life}/${adv.max} life · ${adv.gold.toLocaleString('en')} gold · ${adv.wins} won`, () => go('/adventure')),
      item('New adventure', 'Choose a hero and a starting deck, and set out into a new world.', () => go('/adventure/new')),
      item('Import from Forge', 'Bring a character over from a saved game (.sav).', () => go('/adventure/import')))] : []),
    h('h2', null, 'Look back'),
    h('div.menu', null,
      item('Past drafts', 'See how your old decks did, and play with them again.', () => go('/decks')),
      item('Past games', 'Watch a finished game again, move by move.', () => go('/games'))),
  ));
}

// The server names the lobby in the page that an invitation opens.
const invited = location.pathname.startsWith('/friend/') && document.title.includes(' · ') ? document.title.split(' · ')[0] : '';

// Google sends people back to the first page, so this remembers what they came for.
const AFTER = 'mtgweb.after';

function signIn({ screen }) {
  const name = h('input', { id: 'name', maxLength: 24, required: true, autocomplete: 'nickname' });
  screen(h('form.sheet.home', { onsubmit: guard(async e => { e.preventDefault(); await api('session', { name: name.value }); await render(); }) },
    brand(),
    location.pathname.startsWith('/friend/') && h('p', null, h('b', null, /already started/.test(invited) ? invited : invited ? 'You are invited to ' + invited : 'A friend has invited you to a game.')),
    location.pathname.startsWith('/watch/') && h('p', null, h('b', null, 'A friend lets you watch their game.'), ' Say who you are to see it.'),
    h('p', null, 'Play Magic in your browser, with friends or against the computer.'),
    h('ul.offers', null,
      h('li', null, h('b', null, 'Draft with up to 8 players'), ' from any set or a Commander cube, then play a tournament. The computer fills empty seats.'),
      h('li', null, h('b', null, 'Play one-off games'), ' with up to three friends, with Commander, 60-card or drafted decks.'),
      h('li', null, h('b', null, 'Bring back old drafts'), ' and play with those decks again.')),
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
    }, '.main'), btn('Import from Forge instead', () => go('/adventure/import'), '.quiet'), btn('Back', () => leave('/'), '.quiet'))));
}

/** Sends a saved game of Forge. With keep, it becomes the player's adventure; without, this only tells what would come of it. */
async function sendSave(file, keep) {
  const res = await fetch('/api/adventure/bring' + (keep ? '?keep=1' : ''), { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file })
    .catch(() => { throw new Error('the file could not be sent, so try again'); });
  const out = await res.json().catch(() => ({ error: 'the server sent something unreadable' }));
  if (!res.ok) throw new Error(out.error || 'the request failed');
  return out;
}

async function importAdventure({ screen }) {
  const me = await api('me');
  const result = h('div', { role: 'status' });
  const cards = n => `${n.toLocaleString('en')} card${n === 1 ? '' : 's'}`, some = (n, what) => n > 0 && `${n} ${what}${n > 1 ? 's' : ''}`;
  const show = (file, r) => {
    const lacks = Object.entries(r.lacks).sort(([a], [b]) => a.localeCompare(b)), n = lacks.reduce((s, [, k]) => s + k, 0);
    const idle = [some(r.items, 'item'), some(r.quests, 'quest')].filter(Boolean).join(' and ');
    result.replaceChildren(h('h2', null, r.name || 'Your character'),
      h('p', null, `${r.life} life, ${r.gold.toLocaleString('en')} gold, ${r.shards} shards and ${cards(r.cards)}.`),
      h('ul', null, ...r.decks.map(d => h('li', null, `${d.name}: ${cards(d.cards)}`, d.lacks ? h('span.dear', null, `, ${d.lacks} missing`) : '', d.cards < 40 ? h('span.dear', null, ' (add some: a deck needs 40)') : ''))),
      h('p', null, r.places ? `Their world comes too, with ${r.places.toLocaleString('en')} places on the map.` : 'Their world could not be read, so they set out in a new one.'),
      ...(n ? [h('details', null, h('summary', null, `${cards(n)} not here yet`), h('p.muted', null, 'They are kept for you, and join your collection when they arrive.'), h('p', null, lacks.map(([c, k]) => k > 1 ? `${k} ${c}` : c).join(', ')))] : []),
      ...(idle ? [h('p.muted', null, `Kept as well, but without effect yet: ${idle}.`)] : []),
      h('div.buttons', null, btn('Play on with this character', async () => {
        if (me.adventure && !confirm('This replaces your current adventure. Continue?')) return;
        await sendSave(file, true);
        await go('/adventure', { replace: true });
      }, '.main')));
  };
  const input = h('input', { type: 'file', id: 'save', onchange: async () => {
    const file = input.files[0];
    if (!file) return;
    result.replaceChildren(h('p.muted', null, 'Reading it…'));
    try { show(file, await sendSave(file)); } catch (e) { result.replaceChildren(h('p.dear', null, e.message[0].toUpperCase() + e.message.slice(1) + '.')); }
  } });
  const path = (os, p) => [h('dt', null, os), h('dd', null, h('code', null, p))];
  screen(h('div.sheet', null, h('h1', null, 'Bring your adventure from Forge'),
    h('p', null, 'Your character comes along with their life, gold, shards, cards and decks, and goes on where they stood, in the same world. Dungeons and quests are still to come. Your game in Forge stays as it is.'),
    h('label', { htmlFor: 'save' }, 'A saved game (.sav)'), input,
    h('details', null, h('summary', null, 'Where Forge keeps them'), h('dl', null, ...path('Mac', '~/Library/Application Support/Forge/adventure'), ...path('Windows', '%APPDATA%\\Forge\\adventure'), ...path('Linux', '~/.forge/adventure')),
      h('p.muted', null, 'There is a folder for each world, such as Shandalar. On a Mac, press Shift-Command-G in the file dialog to go there.')),
    result, h('div.buttons', null, btn('Back', () => leave('/'), '.quiet'))));
}

async function map({ screen, onLeave }) {
  const box = h('div.whole', null, h('p.loading', null, 'Unfolding the map…'));
  screen(box);
  const { save } = await api('adventure');
  if (save.duel) { await go('/game/' + save.duel.game, { replace: true, back: '/adventure' }); return; } // it has to be finished first
  const again = () => go('/adventure', { replace: true });
  const to = { onDuel: id => go('/game/' + id, { back: '/adventure' }), onDeck: () => go('/adventure/deck'), onItems: () => go('/adventure/items'), onMenu: () => leave('/') };
  onLeave(save.inside ? await dungeon(box, { ...to, onWorld: again }) : await overworld(box, { ...to, onTown: () => go('/adventure/town'), onDungeon: again }));
}

function game({ screen, onLeave }, id) {
  const box = h('div.whole');
  screen(box);
  onLeave(duel(box, id, { onLeave: guard(() => leave(here().back || '/')), onReplay: guard(() => go('/replay/' + id, { replace: true, back: here().back })) }));
}

/** A game that somebody lets others watch. */
async function watch({ screen, onLeave, title }, code) {
  await api('me'); // or the page asks for a name first
  const box = h('div.whole');
  screen(box);
  onLeave(duel(box, null, { watch: code, title, onLeave: guard(() => leave('/')) }));
}

/** A finished game, to watch again. */
function replay({ screen, onLeave, title }, id) {
  const box = h('div.whole');
  screen(box);
  onLeave(duel(box, id, { replay: true, title, onLeave: guard(() => leave(here().back || '/games')) }));
}

/** Finished games. */
async function pastGames({ screen }) {
  const all = await api('replays'), l = new Intl.ListFormat('en');
  const RESULT = { won: 'Won', lost: 'Lost', drawn: 'Drawn' };
  const foe = f => f.name + (f.leads ? ` (${shortly(f.leads)})` : '');
  screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, 'Past games'), btn('Back', () => leave('/'), '.quiet')),
    h('p.muted', null, 'Watch your games again, move by move. They are kept for 30 days.'),
    all.length ? h('div.menu', null, ...all.map(g => {
      const b = btn(`${g.what} ${g.computer ? 'against' : 'with'} ${l.format(g.foes.map(foe))}`, () => go('/replay/' + g.id));
      b.append(h('small', null, [RESULT[g.result], g.for === 'pod' && 'Tournament', g.leads && `You played ${shortly(g.leads)}`, `${g.turn} turns`, ago(g.updated)].filter(Boolean).join(' · ')));
      return b;
    })) : h('p', null, 'Nothing yet. Games show up here once they are over.')));
}

// ---- towns

async function town({ screen, title }) {
  const act = async body => draw(await api('adventure/town', body));
  async function draw({ save, out }) {
    await fetchFaces([...out.shop.map(w => w.card), ...out.goods.flatMap(g => g.about.cards || [])]);
    title(out.place.name);
    screen(h('div.sheet.wide', null,
      h('header.bar', null, h('h1', null, out.place.name), h('span', null, `${save.gold} gold · ${save.shards || 0} shards · ${save.life}/${save.max} life`)),
      h('div.buttons', null,
        btn('Leave', () => leave('/adventure'), '.main'),
        save.life < save.max && btn('Rest at the inn, 15 gold', () => act({ do: 'rest' })),
        btn('Deck and collection', () => go('/adventure/town/deck')), btn('Items', () => go('/adventure/town/items'))),
      out.goods.length > 0 && h('h2', null, 'Items for sale'),
      out.goods.length > 0 && h('div.things', null, ...out.goods.map(g => thing(g.about, unless(btn(g.owned ? 'You have one' : `Buy for ${g.price} gold`, async () => { await act({ do: 'item', card: g.name }); toast(`Bought ${g.name}`); }, '.main'), g.owned || g.price > save.gold)))),
      h('h2', null, 'Cards for sale'),
      h('div.grid.shop', null, ...out.shop.map((w, i) => {
        const b = cardButton(w.card, { disabled: w.sold || w.price > save.gold, onclick: guard(async () => { await act({ do: 'buy', slot: i }); toast(`Bought ${w.card}`); }) });
        return h('div.ware', null, b, h('span' + (w.price > save.gold ? '.dear' : ''), null, w.sold ? 'Sold' : `${w.price} gold`));
      })),
      h('p.muted', null, 'The stock changes after every third win.')));
  }
  await act({ do: 'look' });
}

// ---- items

const SLOT = { Left: 'Left hand', Right: 'Right hand', Neck: 'Neck', Body: 'Body', Boots: 'Boots', Ability1: 'Staff', Ability2: 'Rune' };

const unless = (button, no) => Object.assign(button, { disabled: no });

/** An item with what it does, the cards it brings and what can be done with it. */
const thing = (a, ...buttons) => h('article.thing' + (a.worn ? '.worn' : '') + (a.broken ? '.broken' : ''), null,
  h('header', null, h('h3', null, a.name), h('small', null, [SLOT[a.slot] || (a.quest ? 'For a quest' : ''), a.broken && 'cracked'].filter(Boolean).join(' · '))),
  a.text && h('p', null, a.text),
  a.does.length > 0 && h('ul', null, ...a.does.map(t => h('li', null, ...symbols(t)))),
  a.lacks && h('p.muted', null, 'Not all of this works here yet.'),
  // Cards that only the adventure has are without a picture, so their text is shown.
  ...[...new Set(a.cards)].filter(c => c.startsWith('extra:')).flatMap(c => (face(c)?.text || '').split('\n').filter(Boolean)).map(t => h('p.rules', null, ...symbols(t))),
  a.cards?.some(c => !c.startsWith('extra:')) && h('div.brings', null, ...[...new Set(a.cards)].filter(c => !c.startsWith('extra:')).map(c => cardButton(c))),
  h('div.buttons', null, ...buttons.filter(Boolean)));

async function items({ screen }, up) {
  const act = async body => draw(await api('adventure/items', body));
  async function draw({ save, out }) {
    const worn = out.items.filter(a => a.worn), rest = out.items.filter(a => !a.worn);
    await fetchFaces(out.items.flatMap(a => a.cards || []));
    const deck = save.decks?.length > 1 ? ` with ${save.decks[save.pick || 0].name}` : '';
    const show = a => thing(a,
      a.slot && (a.worn || !a.broken) && btn(a.worn ? 'Take off' : 'Put on', () => act({ do: 'wear', id: a.id }), a.worn ? '.quiet' : '.main'),
      a.broken && unless(btn(`Repair for ${a.repair} gold`, () => act({ do: 'repair', id: a.id }), '.main'), a.repair > save.gold));
    screen(h('div.sheet.wide', null,
      h('header.bar', null, h('h1', null, 'Items'), h('span', null, `${save.gold} gold · ${save.shards || 0} shards`), btn('Back', () => leave(up), '.quiet')),
      out.items.length ? null : h('p', null, 'Nothing yet. Towns sell items, and some enemies carry them.'),
      worn.length > 0 && h('h2', null, deck ? `Worn${deck}` : 'Worn'), worn.length > 0 && h('div.things', null, ...worn.map(show)),
      rest.length > 0 && h('h2', null, 'In your bag'), rest.length > 0 && h('div.things', null, ...rest.map(show)),
      out.items.length > 0 && h('p.muted', null, 'Each deck remembers what you wear with it. If you lose a duel, something on your neck, body or feet can crack, and does nothing until it is repaired.')));
  }
  await act({ do: 'look' });
}

// ---- decks

const PRICE = { L: 0, C: 4, U: 13, R: 46, M: 106 };

async function deckScreen({ screen }, up, selling) {
  let { save } = await api('adventure');
  screen(await deckEditor({
    title: save.decks ? save.decks[save.pick || 0].name : 'Deck', owned: save.cards, deck: save.deck, back: () => leave(up),
    tools: ed => {
      const decks = save.decks || [{ name: 'First deck' }], at = save.pick || 0;
      const turn = async body => { await ed.store(); await api('adventure/deck', body); await render(); };
      const sel = h('select', { 'aria-label': 'Deck in use', onchange: guard(async () => {
        try { await turn({ pick: +sel.value }); } catch (e) { sel.value = at; throw e; }
      }) }, ...decks.map((d, i) => h('option', { value: i, selected: i === at }, d.name)), ...(decks.length < 20 ? [h('option', { value: decks.length }, 'New deck (a copy)')] : []));
      return [sel, btn('Rename', async () => { const name = prompt('Name of the deck', decks[at].name); if (name?.trim()) await turn({ name }); }, '.quiet')];
    },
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
    { path: /^\/pod\/([\w-]+)$/, show: pod, title: 'Draft' },
    { path: /^\/constructed$/, show: built('list', ''), title: 'Constructed Commander' },
    { path: /^\/sixty$/, show: built('list', 'sixty'), title: '60-card constructed' },
    { path: /^\/sixty\/import$/, show: built('add', 'sixty'), title: 'Import a deck', up: '/sixty' },
    { path: /^\/constructed\/import$/, show: built('add', ''), title: 'Import a deck', up: '/constructed' },
    { path: /^\/constructed\/([\w-]+)$/, show: built('open'), title: 'Deck', up: '/constructed' },
    { path: /^\/constructed\/([\w-]+)\/edit$/, show: built('edit'), title: 'Edit deck', up: '/constructed' },
    { path: /^\/game\/([\w-]+)$/, show: game, title: 'Duel' },
    { path: /^\/games$/, show: pastGames, title: 'Past games' },
    { path: /^\/replay\/([\w-]+)$/, show: replay, title: 'Replay', up: '/games' },
    { path: /^\/watch\/([\w-]+)$/, show: watch, title: 'Watch a game' },
    { path: /^\/account$/, show: page => account(page, config), title: 'Your account' },
    { path: /^\/admin$/, show: admin, title: 'Admin' },
    { path: /^\/admin\/player\/([\w-]+)$/, show: admin, title: 'Player', up: '/admin' },
    { path: /^\/admin\/event\/([\w-]+)$/, show: adminDraft, title: 'Draft', up: '/admin' },
    { path: /^\/admin\/brew\/([\w-]+)$/, show: adminBrew, title: 'Deck', up: '/admin' },
    { path: /^\/friend$/, show: newLobby, title: 'Play with friends' },
    { path: /^\/friend\/(\w+)$/, show: friend, title: 'Play with friends' },
    { path: /^\/adventure$/, show: map, title: 'Adventure' },
    { path: /^\/adventure\/new$/, show: newAdventure, title: 'New adventure' },
    { path: /^\/adventure\/import$/, show: importAdventure, title: 'Import from Forge', up: '/' },
    { path: /^\/adventure\/deck$/, show: page => deckScreen(page, '/adventure'), title: 'Deck' },
    { path: /^\/adventure\/town$/, show: town, title: 'Town', up: '/adventure' },
    { path: /^\/adventure\/items$/, show: page => items(page, '/adventure'), title: 'Items', up: '/adventure' },
    { path: /^\/adventure\/town\/items$/, show: page => items(page, '/adventure/town'), title: 'Items', up: '/adventure' },
    { path: /^\/adventure\/town\/deck$/, show: page => deckScreen(page, '/adventure/town', true), title: 'Deck', up: '/adventure' },
  ], signIn);
  if (q.has('welcome')) rename((await api('me')).name, 'Welcome');
  if (q.get('signin') === 'failed') toast('Signing in with Google did not work. Please try again.');
})();
