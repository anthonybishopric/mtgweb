// The screens, and the addresses they are at.
import { h, api, btn, guard, toast, dialog, ago, outdated, setSetting } from './util.js';
import { fetchFaces, face, cardButton, symbols } from './cards.js';
import { keyed } from './keys.js';
import { deckEditor } from './decks.js';
import { limited } from './limited.js';
import { brews } from './brews.js';
import { friend, newLobby, draftFriends, reopen } from './friend.js';
import { pod } from './pod.js';
import { mark } from './standings.js';
import { account } from './account.js';
import { avatar } from './avatar.js';
import { admin, adminDraft, adminBrew } from './admin.js';
import { quitGame, quitLobby, quitPod, withQuit } from './quit.js';
import { duel } from './duel.js';
import { questLog } from './quests.js';
import { collection } from './collection.js';
import { offer } from './shop.js';
import { deckName, overworld, spoils, unfold } from './map.js';
import { dungeon } from './dungeon.js';
import { start, render, go, leave, here } from './router.js';

let config = {};

const brand = () => h('h1.brand', null, h('img', { src: '/favicon.png', alt: '', width: 96, height: 96, draggable: false }), h('span', null, 'Darksteel Forge'));

const shortly = l => l.map(n => n.split(',')[0]).join(' and ');

/** When a game that is not longplay goes away, if that is soon. */
const fades = t => { const left = 24 - (Date.now() - new Date(t)) / 3600e3; return left < 12 && `gone in ${left < 1 ? 'less than an hour' : `${Math.floor(left)} h`} unless played`; };

/** What is under way: games, drafts, and lobbies for long games. Those that wait for the player come first, and only they are gold.
    The adventure, if there is one, is always the last. */
function underway(games, tables, item, adventure) {
  const all = [...games.map(g => ({ mine: !!g.mine && !g.computer && !g.out, draw: cls => gameLine(g, item, cls) })), ...tables.map(t => ({ mine: !!t.mine, draw: cls => tableLine(t, item, cls) }))]
    .sort((a, b) => b.mine - a.mine);
  if (!all.length && !adventure) return [];
  const cut = Math.max(5, all.filter(x => x.mine).length), one = x => x.draw(x.mine ? '.main' : ''), menu = h('div.menu.underway', null, ...all.slice(0, cut).map(one));
  if (all.length > cut) {
    const more = btn(`${all.length - cut} more`, () => more.replaceWith(...all.slice(cut).map(one)), '.quiet');
    menu.append(more);
  }
  if (adventure) menu.append(adventure);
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
    if (t.t === 'lobby') return t.with.length || t.long ? [t.mine ? 'Say that you are ready' : 'You are ready', `${t.ready} of ${t.with.length + 1} ready`, 'not started yet'] : ['Open lobby', 'nobody else is here yet'];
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
    () => t.t === 'lobby' ? quitLobby(t.id, t.with, t.inn) : quitPod(t.id, t.with, t.stage), render);
}

// Somebody who comes back to the start page sees how things are now.
document.addEventListener('visibilitychange', () => { if (!document.hidden && location.pathname === '/' && !document.querySelector('dialog[open]') && document.querySelector('.home')) render(); });

/** Lobbies that were closed, which can be opened again for a day. */
function closed(tables, item) {
  const l = new Intl.ListFormat('en');
  return tables.length ? [h('h2', null, 'Closed lobbies'), h('div.menu', null, ...tables.map(t => item('Reopen ' + (t.with.length ? t.what.replace(/Friends$/, l.format(t.with)) : t.what.replace(/ with Friends$/, '')),
    `${t.by || 'You'} closed it ${ago(t.at)}. The link works again once it is open.`, () => reopen(t.id))))] : [];
}

async function home({ screen }) {
  const me = await api('me');
  const [games, open] = await Promise.all([me.games?.length ? api('games') : [], api('waiting')]);
  if (outdated()) { setSetting('renewed', Date.now()); location.reload(); return; } // nothing is lost here
  const all = me.adventure ? await api('adventures') : [], adv = all.find(a => !a.id);
  const item = (name, what, f, cls) => { const b = btn(name, f, cls); b.append(h('small', null, ...[what].flat())); return b; };
  screen(h('div.sheet.home', null,
    brand(),
    h('button.hello', { type: 'button', title: 'Your account', onclick: guard(() => go('/account')) }, avatar(me.avatar, me.name), h('span', null, `Welcome back, ${me.name}.`, h('small', null, 'Your account'))),
    me.guest && config.google ? h('p.muted', null, 'You are a guest, known only to this browser. ', h('a', { href: '/auth/google' }, 'Sign up with Google'), ' to keep your progress and play from anywhere.') : null,
    ...underway(games.filter(g => g.id !== adv?.duel), open.filter(t => ['lobby', 'pod', 'done'].includes(t.t)), item,
      adv && item('Continue your adventure', [shared(adv), about(adv)].filter(Boolean).join(' · '), () => go('/adventure'))),
    ...closed(open.filter(t => t.t === 'shut'), item),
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
    h('h2', null, 'Adventure'),
    h('div.menu', null,
      all.length > 1 && item('Your adventures', `You have ${all.length}. Go on with another one.`, () => go('/adventures')),
      item('New adventure', 'Choose a hero and a starting deck, and set out into a new world.', () => go('/adventure/new')),
      item('Import from Forge', 'Bring a character over from a saved game (.sav).', () => go('/adventure/import'))),
    h('h2', null, 'Look back'),
    h('div.menu', null,
      item('Past drafts', 'See how your old decks did, and play with them again.', () => go('/decks')),
      item('Past games', 'Watch a finished game again, move by move.', () => go('/games'))),
    h('p.muted', null, h('a', { href: '/credits', onclick: e => { e.preventDefault(); go('/credits'); } }, 'Credits')),
  ));
}

/** Whose work this is built on. The packs are those that data/art.json clears. */
function credits({ screen }) {
  const out = (href, text) => h('a', { href, target: '_blank', rel: 'noopener' }, text);
  screen(h('div.sheet', null, h('h1', null, 'Credits'),
    h('p', null, 'Darksteel Forge is a port of parts of ', out('https://github.com/Card-Forge/forge', 'Forge'), ', by its many contributors, and is free software under the same license, the GNU GPL 3. ', out('https://github.com/anthonybishopric/mtgweb', 'The source is here'), '.'),
    h('h2', null, 'Pictures in the adventure'),
    h('p', null, 'Pixel art by ', out('https://iknowkingrabbit.itch.io/', 'Aleksandr Makarov (IKnowKingRabbit)'), ', from his Heroic Asset Series, by ', out('https://elthen.itch.io/', 'Elthen'), ', and by ', out('https://kenney.nl', 'Kenney'), ' and other artists of ', out('https://opengameart.org', 'OpenGameArt'), '. Some pictures were recolored or edited for Forge. ', out('https://github.com/anthonybishopric/mtgweb/blob/main/data/art.json', 'This list'), ' has the source of each.'),
    h('h2', null, 'Cards'),
    h('p', null, 'Card pictures come from ', out('https://scryfall.com', 'Scryfall'), '. Magic: The Gathering, its card names, rules text and art belong to Wizards of the Coast. This is an unofficial fan project, not affiliated with or endorsed by them.'),
    h('div.buttons', null, btn('Back', () => leave('/'), '.quiet'))));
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

const COLORS = { W: ['White', 'w'], U: ['Blue', 'u'], B: ['Black', 'b'], R: ['Red', 'r'], G: ['Green', 'g'] };
const PLANS = {
  White: 'Small creatures that work together', Blue: 'Flyers, tricks and countermagic', Black: 'Removal, and value from the graveyard',
  Red: 'Burn and quick attacks', Green: 'The biggest creatures on the board',
  Azorius: 'White and blue', Dimir: 'Blue and black', Rakdos: 'Black and red', Gruul: 'Red and green', Selesnya: 'Green and white',
  Orzhov: 'White and black', Golgari: 'Black and green', Simic: 'Green and blue', Izzet: 'Blue and red', Boros: 'Red and white',
};
const MODES = { Constructed: 'Decks of 40 cards or more, with up to four of each', Commander: 'Decks of 100 different cards with a commander. Enemies keep their usual decks' };

const heroName = x => { const [race, sex] = x.split('_'); return `${race[0].toUpperCase()}${race.slice(1)} (${sex === 'f' ? 'female' : 'male'})`; };
const about = a => [a.mode, a.level, `${a.life}/${a.max} life`, `${a.gold.toLocaleString('en')} gold`, `${a.wins} won`].filter(Boolean).join(' · ');

const shared = a => a.realm && (a.with ? `Shared with ${new Intl.ListFormat('en').format(a.with)}` : 'Shared world, nobody else yet');

const gold = n => `${n.toLocaleString('en')} gold`, shards = n => `${n} shard${n > 1 ? 's' : ''}`;

/** All adventures of the player, to go on with any of them. */
async function adventures({ screen }) {
  const all = await api('adventures');
  screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, 'Your adventures'), btn('Back', () => leave('/'), '.quiet')),
    h('p.muted', null, 'Each has its own character, and waits for you where you left it.'),
    h('div.menu', null, ...all.map(a => {
      const name = a.name || heroName(a.hero);
      const b = btn(name, async () => { if (a.id) await api('adventures', { take: a.id }); await go('/adventure'); }, a.id ? '' : '.main');
      b.append(h('small', null, [!a.id && 'You are here', a.forge && 'From Forge', shared(a), about(a), a.duel && 'In a duel', ago(a.played)].filter(Boolean).join(' · ')));
      if (!a.id) return b;
      const end = btn('×', async () => { if (!confirm(`Delete the adventure of ${name} with ${a.gold.toLocaleString('en')} gold and ${a.wins} won duels? This cannot be undone.`)) return; await api('adventures', { drop: a.id }); await render(); }, '.quiet.end');
      end.title = end.ariaLabel = `Delete the adventure of ${name}`;
      return h('div.kept', null, b, end);
    })),
    h('div.buttons', null, btn('New adventure', () => go('/adventure/new')), btn('Import from Forge', () => go('/adventure/import')))));
}

const SHARING = 'Everybody has their own character, cards, gold and quests. What one of you beats or takes in a dungeon or castle is gone for all, unless somebody has a quest there: they find the place untouched.';

/** Goes on with the adventure in a shared world. */
async function resume(code) {
  const a = (await api('adventures')).find(a => a.realm === code);
  if (a?.id) await api('adventures', { take: a.id });
  await go('/adventure', { replace: true });
}

/** The shared world that the player is in: who else is, and the events that they can join. */
async function world({ screen, title }) {
  const { save, out: w } = await api('adventure/realm', { do: 'look' });
  title(w.title);
  const url = `${location.origin}/world/${w.code}`, link = h('input', { id: 'link', readOnly: true, value: url, onfocus: () => link.select() });
  const enter = (e, what, name, can) => unless(btn(what, async () => { await api('adventure/realm', { do: 'join', lobby: e.lobby, with: name }); await go('/friend/' + e.lobby); }, name === 'gold' ? '.main' : ''), !can);
  screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, w.title), keyed(btn('To the map', () => leave('/adventure'), '.quiet'), 'escape')),
    h('p.muted', null, SHARING),
    w.full ? h('p', null, 'This world is full.') : h('section.invite', null, h('label', { htmlFor: 'link' }, 'Whoever has this link can join'), h('div.buttons', null, link,
      btn('Copy link', async () => { try { await navigator.clipboard.writeText(url); toast('Copied the link'); } catch { link.focus(); throw new Error('copy the selected link yourself'); } }, '.main'),
      navigator.share && matchMedia('(pointer: coarse)').matches && btn('Share', () => navigator.share({ title: w.title, url }).catch(() => {})))),
    h('h2', null, 'Who is here'),
    h('ul.dwellers', null, ...w.people.map(p => h('li', null, avatar(p.avatar, p.name), h('b', null, p.mine ? `${p.name} (you)` : p.name),
      h('span', null, [heroName(p.hero), p.seen && (p.where ? `in ${p.where}` : 'on the map'), !p.mine && (p.here ? 'playing now' : p.seen ? ago(p.seen) : 'not seen yet')].filter(Boolean).join(' · '))))),
    h('h2', null, 'Events to join'),
    ...(w.events || []).map(e => h('article.thing', null, h('header', null, h('h3', null, contestName(e)), h('small', null, [e.inn, `with ${e.host}`].filter(Boolean).join(' · '))),
      save.contest ? h('p', null, 'You have entered an event already. Finish it first.') : [h('p', null, 'You pay your own fee and win your own prizes. If it begins without you, you get the fee back.'), prizeList(e),
        h('div.buttons', null, enter(e, `Enter for ${gold(e.gold)}`, 'gold', save.gold >= e.gold), enter(e, `Enter for ${shards(e.shards)}`, 'shards', (save.shards || 0) >= e.shards), e.have && enter(e, `Enter with a ${e.coin}`, 'coin', true))])),
    !w.events && h('p.muted', null, 'When somebody here enters a draft or sealed tournament at an inn and invites friends, you can join it from here.')));
}

async function newAdventure({ screen, title }, code) {
  const [{ starts, heroes }, world] = await Promise.all([api('starters'), code && api('realm/' + code)]);
  if (world) title(world.title);
  if (world?.mine) { await resume(world.code); return; }
  const pick = { level: (starts.find(s => s.usual) || starts[0]).level, mode: 'Constructed', color: 'W', hero: heroes.find(x => x === 'human_f') || heroes[0] };
  const choice = (key, options) => h('select', { id: key, onchange: e => { pick[key] = e.target.value; draw(); } }, ...options.map(([value, text]) => h('option', { value, selected: value === pick[key] }, text)));
  const radios = (key, options) => options.map(([value, name, text, cls]) => h('label.starter' + (cls ? '.' + cls : ''), null,
    h('input', { type: 'radio', name: key, value, checked: value === pick[key], onchange: () => { pick[key] = value; draw(); } }), h('b', null, name), h('span', null, text)));
  const decks = h('div.starters'), says = h('p.muted', { role: 'status' });
  const modes = h('div.starters', null, ...radios('mode', Object.entries(MODES).map(([m, text]) => [m, m, text])));
  const note = h('p.muted', { hidden: true }, SHARING);
  const people = choice('hero', heroes.map(x => [x, heroName(x)]));
  const levels = choice('level', starts.map(s => [s.level, s.level]));
  function draw() {
    const s = starts.find(s => s.level === pick.level), foes = s.foes === 1 ? 'their usual life' : `${String(s.foes)} times their usual life`;
    says.textContent = `You begin with ${s.life} life and ${s.gold} gold. Enemies have ${foes}.`;
    decks.replaceChildren(...radios('color', Object.entries(COLORS).filter(([c]) => s.decks[`${pick.mode} ${c}`]).map(([c, [name, cls]]) => {
      const n = s.decks[`${pick.mode} ${c}`], own = n.split(' ').pop();
      return pick.mode === 'Commander' ? [c, name, n, cls] : [c, PLANS[own] ? own : name, PLANS[own] || n, cls];
    })));
  }
  draw();
  const names = world && new Intl.ListFormat('en').format(world.people.map(p => p.name));
  const where = world ? [h('p', null, `${names} ${world.people.length > 1 ? 'are' : 'is'} there already. ${SHARING}`), world.full && h('p.dear', null, 'This world is full.')]
    : [h('h2', null, 'World'), h('div.starters', null, ...[['', 'On your own', 'A world that only you are in'], ['1', 'Shared with friends', 'You get a link, and whoever has it can set out in the same world']].map(([v, name, text]) =>
      h('label.starter', null, h('input', { type: 'radio', name: 'share', value: v, checked: !v, onchange: () => { pick.share = !!v; note.hidden = !v; } }), h('b', null, name), h('span', null, text)))), note];
  screen(h('div.sheet', null, h('h1', null, world ? world.title : 'New adventure'), ...where, h('h2', null, 'How to play'), modes,
    h('label', { htmlFor: 'level' }, 'Difficulty'), levels, says, h('h2', null, 'Starting deck'), decks, h('label', { htmlFor: 'hero' }, 'Your hero'), people,
    h('div.buttons', null, btn('Set out', async () => {
      await api('adventure/new', { ...pick, realm: world?.code });
      await go(pick.share ? '/adventure/world' : '/adventure', { replace: true });
    }, '.main'), !world && btn('Import from Forge instead', () => go('/adventure/import'), '.quiet'), keyed(btn('Back', () => leave('/'), '.quiet'), 'escape'))));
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
  const result = h('div', { role: 'status' });
  const cards = n => `${n.toLocaleString('en')} card${n === 1 ? '' : 's'}`, some = (n, what) => n > 0 && `${n} ${what}${n > 1 ? 's' : ''}`;
  const show = (file, r) => {
    const lacks = Object.entries(r.lacks).sort(([a], [b]) => a.localeCompare(b)), n = lacks.reduce((s, [, k]) => s + k, 0);
    result.replaceChildren(h('h2', null, r.name || 'Your character'),
      (r.mode || r.level) && h('p.muted', null, [r.mode, r.level && `${r.level} level`].filter(Boolean).join(', ')),
      h('p', null, `${r.life} life, ${r.gold.toLocaleString('en')} gold, ${r.shards} shards and ${cards(r.cards)}.`),
      h('ul', null, ...r.decks.map(d => h('li', null, `${d.name}: ${cards(d.cards)}`, d.lacks ? h('span.dear', null, `, ${d.lacks} missing`) : '', d.cards < (r.mode ? 100 : 40) ? h('span.dear', null, ` (add some: a deck needs ${r.mode ? 100 : 40})`) : ''))),
      h('p', null, r.places ? `Their world comes too, with ${r.places.toLocaleString('en')} places on the map.` : 'Their world could not be read, so they set out in a new one.'),
      ...(n ? [h('details', null, h('summary', null, `${cards(n)} not here yet`), h('p.muted', null, 'They are kept for you, and join your collection when they arrive.'), h('p', null, lacks.map(([c, k]) => k > 1 ? `${k} ${c}` : c).join(', ')))] : []),
      ...(r.items || r.quests ? [h('p', null, `They bring ${[some(r.items, 'item'), some(r.quests, 'quest')].filter(Boolean).join(' and ')}.`)] : []),
      h('div.buttons', null, btn('Play on with this character', async () => {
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
    h('p', null, 'Your character comes along with their life, gold, shards, cards and decks, and goes on where they stood, in the same world. What they did in dungeons counts, and quests go on. Your game in Forge stays as it is, and so do your other adventures here.'),
    h('label', { htmlFor: 'save' }, 'A saved game (.sav)'), input,
    h('details', null, h('summary', null, 'Where Forge keeps them'), h('dl', null, ...path('Mac', '~/Library/Application Support/Forge/adventure'), ...path('Windows', '%APPDATA%\\Forge\\adventure'), ...path('Linux', '~/.forge/adventure')),
      h('p.muted', null, 'There is a folder for each world, such as Shandalar. On a Mac, press Shift-Command-G in the file dialog to go there.')),
    result, h('div.buttons', null, keyed(btn('Back', () => leave('/'), '.quiet'), 'escape'))));
}

async function map({ screen, onLeave }) {
  const box = h('div.whole', null, h('p.loading', null, 'Unfolding the map…'));
  screen(box);
  const world = await unfold(), { save } = world;
  if (save.duel) { await go('/game/' + save.duel.game, { replace: true, back: '/adventure' }); return; } // it has to be finished first
  if (save.inside?.bout) { await go('/adventure/place/' + save.inside.bout.thing, { replace: true }); return; } // so has a visit to an arena
  const again = () => go('/adventure', { replace: true });
  const to = { onDuel: id => go('/game/' + id, { back: '/adventure' }), onDeck: () => go('/adventure/deck'), onWorldPage: () => go('/adventure/world'), onItems: () => go('/adventure/items'), onQuests: () => go('/adventure/quests'), onMenu: () => leave('/') };
  onLeave(save.inside ? await dungeon(box, { ...to, onWorld: again, onPlace: id => go('/adventure/place/' + id) }) : await overworld(box, { ...to, world, onDungeon: again }));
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
  onLeave(duel(box, id, { replay: true, title, onLeave: guard(() => leave(here().back || (here().from?.startsWith('/games/') ? here().from : '/games'))) }));
}

// The parts of the site that games belong to.
const AREAS = { kept: 'Kept', drafts: 'Drafts with friends', friends: 'One-off games with friends', solo: 'Drafts on your own', decks: 'Constructed against the computer', adventure: 'Adventure' };

/** Finished games, all or those of one area. */
async function pastGames({ screen }, of = '') {
  const { games: all, count } = await api('replays' + (of && '?of=' + of)), l = new Intl.ListFormat('en');
  const RESULT = { won: 'Won', lost: 'Lost', drawn: 'Drawn' };
  const foe = f => f.name + (f.leads ? ` (${shortly(f.leads)})` : '');
  screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, 'Past games'), btn('Back', () => leave('/'), '.quiet')),
    h('p.muted', null, 'Watch your games again, move by move. They are deleted after 90 days, except for those that you keep with the ☆.'),
    Object.keys(count).length > 1 || of ? h('nav.buttons.areas', { ariaLabel: 'Which games' }, ...[['', 'All', Object.entries(count).reduce((a, [k, n]) => k === 'kept' ? a : a + n, 0)], ...Object.entries(AREAS).map(([k, name]) => [k, name, count[k] || 0])]
      .filter(([k, , n]) => n || k === of || !k).map(([k, name, n]) => h('button' + (k === of ? '.main' : ''), { type: 'button', 'aria-pressed': String(k === of), onclick: guard(() => go(k ? '/games/' + k : '/games', { replace: true })) }, `${name} ${n}`))) : null,
    all.length ? h('div.menu', null, ...all.map(g => {
      const b = btn(`${g.what} ${g.computer ? 'against' : 'with'} ${l.format(g.foes.map(foe))}`, () => go('/replay/' + g.id));
      b.append(h('small', null, [RESULT[g.result], g.for === 'pod' && 'Tournament', g.leads && `You played ${shortly(g.leads)}`, `${g.turn} turns`, ago(g.updated)].filter(Boolean).join(' · ')));
      const star = btn('', async () => { await api(`replays/${g.id}/keep`, { on: !g.kept }); await render(); }, '.quiet.end');
      star.textContent = g.kept ? '★' : '☆';
      star.title = star.ariaLabel = g.kept ? 'Kept for good. Click to let it be deleted after 90 days' : 'Keep this replay for good';
      star.setAttribute('aria-pressed', String(!!g.kept));
      return h('div.kept', null, b, star);
    })) : h('p', null, of === 'kept' ? 'You keep no replays yet.' : 'Nothing yet. Games show up here once they are over.'),
    all.length === 40 && h('p.muted', null, 'These are the latest 40.')));
}

// ---- towns

/** A shop, an inn, a spell smith, a shard trader or an arena, inside a town or a dungeon. */
async function stall({ screen, title }, id) {
  const wish = { set: '', rarity: '', colors: '', cost: '' };
  const send = body => api('adventure/stall', { id: +id, wish, ...body });
  const act = async (body, said) => shown(await send(body), body, said);
  const shown = async (r, body, said) => {
    const got = r.out.got;
    if (said) toast(said);
    await draw(r);
    if (got && (got.cards || got.items || got.gold || got.shards)) await spoils(got, body.do === 'quit' ? 'Your winnings' : 'You open the pack');
  };
  const PAGES = {
    async shop(save, x) {
      const cards = x.wares.map((w, i) => [w, i]).filter(([w]) => w.kind === 'card'), rest = x.wares.map((w, i) => [w, i]).filter(([w]) => w.kind !== 'card');
      await fetchFaces([...cards.map(([w]) => w.name), ...Object.values(x.about || {}).flatMap(a => a.cards || [])]);
      // Nothing is bought without a question. Packs open after it has gone.
      const ask = (w, i, more) => offer({ name: w.name, price: w.price, ...more }, save.gold, async () => { const body = { do: 'buy', slot: i }, r = await send(body); setTimeout(guard(() => shown(r, body, `Bought ${w.name}`))); });
      const buy = (w, i, text) => unless(btn(w.owned ? 'You have one' : w.sold ? 'Sold' : `Buy for ${gold(w.price)}`, () => ask(w, i, { text }), '.main'), w.owned || w.sold || w.price > save.gold);
      const PACK = 'A booster pack. You open it at once, and the cards go to your collection.', LIFE = 'Your life total grows by 1 for the rest of the adventure.', what = w => w.kind === 'pack' ? PACK : LIFE;
      return [
        rest.length > 0 && h('div.things', null, ...rest.map(([w, i]) => w.kind === 'item' ? thing(x.about[w.name], buy(w, i, x.about[w.name].text)) :
          h('article.thing', null, h('header', null, h('h3', null, w.name)), h('p', null, what(w)), h('div.buttons', null, buy(w, i, what(w)))))),
        cards.length > 0 && h('div.grid.shop', null, ...cards.map(([w, i]) => h('div.ware', null,
          cardButton(w.name, { disabled: w.sold, onclick: () => ask(w, i, { card: true }) }),
          h('span' + (w.price > save.gold ? '.dear' : ''), null, w.sold ? 'Sold' : gold(w.price))))),
        !x.wares.length && h('p', null, 'The shelves are empty today.'),
        h('div.buttons', null, x.fresh > 0 && unless(btn(`Ask for other wares, ${shards(x.fresh)}`, () => act({ do: 'restock' })), x.fresh > (save.shards || 0)), btn('Sell cards', () => go('/adventure/cards'))),
        h('p.muted', null, 'New wares come in after every third duel you win.')];
    },
    async inn(save, x) {
      const e = x.event, pay = (what, name, can) => unless(btn(what, async () => { await send({ do: 'compete', with: name }); await go('/adventure/event'); }, name === 'gold' ? '.main' : ''), !can);
      return [h('section.contest', null, h('h2', null, save.contest ? 'Your event' : e ? `Tonight: ${contestName(e)}` : 'Events'),
          save.contest ? [h('p', null, `You have entered a ${contestName(save.contest)}${save.contest.inn ? ` in ${save.contest.inn}` : ''}.`), h('div.buttons', null, btn('Go to your event', () => go('/adventure/event'), '.main'))]
            : e ? [h('p', null, e.kind === 'sealed' ? 'Open six packs, build a deck from them and play three matches.' : 'Draft three packs at a table of eight, build a deck and play three matches.', ' Play it alone with the computer, or ask friends to the table. Your own deck, your life and what you wear play no part in it.'),
              prizeList(e),
              h('div.buttons', null, pay(`Enter for ${gold(e.gold)}`, 'gold', save.gold >= e.gold), pay(`Enter for ${shards(e.shards)}`, 'shards', (save.shards || 0) >= e.shards), e.have && pay(`Enter with a ${e.coin}`, 'coin', true))]
              : h('p', null, 'There is no event here at the moment. Come back another day, or try another town.'))];
    },
    shardtrader: (save, x) => [h('p', null, 'Mana shards power what you carry, and pay for new wares in shops.'),
      h('div.buttons', null, unless(btn(`Buy ${shards(x.trade[0])} for ${gold(x.trade[1])}`, () => act({ do: 'trade' }), '.main'), save.gold < x.trade[1]),
        unless(btn(`Sell ${shards(x.trade[0])} for ${gold(x.trade[2])}`, () => act({ do: 'trade', shards: true })), (save.shards || 0) < x.trade[0]))],
    async spellsmith(save, x) {
      if (x.offer) {
        await fetchFaces([x.offer.card]);
        const price = n => x.offer.gold ? gold(Math.floor(x.offer.gold * n)) : shards(Math.floor(x.offer.shards * n));
        return [h('p', null, 'The smith has made this card. Take it, or leave it for a tenth of the price.'), h('div.grid', null, cardButton(x.offer.card)),
          h('div.buttons', null, btn(`Take it for ${price(1)}`, () => act({ do: 'take' }, `${x.offer.card} is yours`), '.main'), btn(`Leave it for ${price(0.1)}`, () => act({ do: 'decline' }), '.quiet'))];
      }
      const pick = (label, key, options) => h('label', null, label, h('select', { onchange: guard(async e => { wish[key] = e.target.value; await act({ do: 'look' }); }) }, ...options.map(([v, t]) => h('option', { value: v, selected: wish[key] === v }, t))));
      const paint = l => h('button.dye' + (wish.colors.includes(l) ? '.on' : ''), { type: 'button', 'aria-pressed': String(wish.colors.includes(l)), 'aria-label': { W: 'White', U: 'Blue', B: 'Black', R: 'Red', G: 'Green', C: 'Colorless' }[l], onclick: guard(async () => {
        wish.colors = l === 'C' ? (wish.colors === 'C' ? '' : 'C') : [...'WUBRG'].filter(k => k === l ? !wish.colors.includes(l) : wish.colors.includes(k)).join('');
        await act({ do: 'look' });
      }) }, ...symbols(`{${l}}`));
      return [h('p', null, 'The smith makes one card at random from all that fit. The more you ask for, the more it costs.'),
        h('div.wish', null, pick('Set', 'set', [['', 'Any set'], ...x.sets.map(p => [p.code, p.name])]), pick('Rarity', 'rarity', [['', 'Any rarity'], ['C', 'Common'], ['U', 'Uncommon'], ['R', 'Rare'], ['M', 'Mythic rare']]),
          pick('Mana value', 'cost', [['', 'Any'], ['0-2', '0 to 2'], ['3-5', '3 to 5'], ['6-8', '6 to 8'], ['9+', '9 or more']]), h('div.dyes', { role: 'group', 'aria-label': 'Exactly these colors' }, ...[...'WUBRGC'].map(paint))),
        h('p', null, x.fits ? `${x.fits.toLocaleString('en')} card${x.fits > 1 ? 's' : ''} could come out.` : 'No card is like that.'),
        h('div.buttons', null, unless(btn(`Make one for ${gold(x.fee[0])}`, () => act({ do: 'pull' }), '.main'), !x.fits || save.gold < x.fee[0]), unless(btn(`Make one for ${shards(x.fee[1])}`, () => act({ do: 'pull', shards: true })), !x.fits || (save.shards || 0) < x.fee[1]))];
    },
    arena(save, x) {
      const next = x.field?.at(-1);
      const fight = async () => { const { out } = await api('adventure/duel', { thing: +id }); await go('/game/' + out.game, { back: '/adventure' }); };
      return [h('p', null, x.field ? (x.won ? `You won ${x.won} of ${x.rounds} rounds. ` : '') + `${x.field.length > 1 ? `${x.field.length} others are still in it` : 'This is the final'}. Next you meet ${next.name}.`
        : `${2 ** x.rounds - 1} others fight here besides you. Win ${x.rounds} duels in a row to win it all. You keep the prizes of every round you won, and only the fee is lost.`),
        h('ol.prizes', null, ...x.prizes.map((l, i) => h('li' + (x.field && i < x.won ? '.won' : ''), null, new Intl.ListFormat('en').format(l)))),
        x.field && h('p.muted', null, 'Still in: ' + [...x.field.map(f => f.name), 'you'].join(', ') + '.'),
        h('div.buttons', null, x.field ? btn(`Fight ${next.name}`, fight, '.main') : unless(btn(`Enter for ${gold(x.price)}`, () => act({ do: 'join' }), '.main'), save.gold < x.price),
          x.field && btn(x.won ? 'Leave with your prizes' : 'Give up', () => act({ do: 'quit' }), '.quiet'))];
    },
  };
  async function draw({ save, out: { stall: x } }) {
    title(x.name);
    const inside = x.closed ? [h('p', null, 'It is closed.')] : await PAGES[x.kind](save, x);
    screen(h('div.sheet.wide', null,
      h('header.bar', null, h('h1', null, x.name), h('span', null, `${gold(save.gold)} · ${shards(save.shards || 0)} · ${save.life}/${save.max} life`), !x.field && keyed(btn(`Back to ${x.place}`, () => leave('/adventure'), '.quiet'), 'escape')),
      ...inside));
  }
  const first = await send({ do: 'look' });
  await draw(first);
  if (first.save.reward) { await spoils(first.save.reward, '', first.save.level); await api('adventure/seen', {}); }
}

// ---- drafts and sealed tournaments at inns

const contestName = e => `${e.name || ''} ${e.kind === 'sealed' ? 'sealed tournament' : 'draft'}`.trim();
const prizeList = e => h('ul.prizes', null, h('li', null, 'No match won: a booster pack'), h('li', null, 'One: two booster packs'), h('li', null, `Two: two booster packs and a ${e.kind === 'sealed' ? 'Silver ' : ''}Challenge Coin, which pays for another ${e.kind === 'sealed' ? 'sealed tournament' : 'draft'}`),
  h('li', null, `All three: all that, and you keep ${e.kind === 'sealed' ? 'every card you opened' : 'the deck you drafted'}`));

async function contest({ screen, title }) {
  const send = what => api('adventure/event', { do: what });
  const { save, out: v } = await send('look');
  title(contestName(v));
  const prizes = async () => {
    const { out } = await send('prizes');
    if (out?.got) await spoils(out.got, 'Your prizes');
    await leave('/adventure');
  };
  const refund = async () => { await send('refund'); await leave('/adventure'); };
  const wins = `${v.won} match${v.won === 1 ? '' : 'es'}`;
  const body = {
    new: () => [h('p', null, 'Your place is paid for. Whom do you want to play with?'), prizeList(v), h('div.buttons', null,
      btn('Play with the computer', async () => { const { out } = await send('alone'); await go(out.stage === 'draft' ? '/pod/' + out.pod : '/event/' + out.event); }, '.main'),
      btn('Invite friends', async () => { const { out } = await send('friends'); await go('/friend/' + out.lobby); })),
      h('p.muted', null, save.realm ? 'Those who share this world with you find the event on its page and can enter it for their own fee and prizes. Other friends' : 'Friends', ' need no adventure of their own and pay nothing. The prizes are yours. The computer takes the seats that stay empty.')],
    lobby: () => [h('p', null, v.joined ? 'You have entered it. It starts in the lobby.' : 'Your friends can join in the lobby. The event starts there.'), h('div.buttons', null, btn('Go to the lobby', () => go('/friend/' + v.lobby), '.main'), v.joined && btn('Withdraw', refund))],
    gone: () => [h('p', null, 'This event was called off or began without you, so you get back what you paid.'), h('div.buttons', null, btn('Take it back', refund, '.main'))],
    on: () => [h('p', null, `It is going on. You have won ${wins} so far.`), prizeList(v), h('div.buttons', null, btn('Go on playing', () => go('/pod/' + v.pod), '.main'))],
    over: () => [h('p', null, `It is over. You won ${wins}.`), h('div.buttons', null, btn('Take your prizes', prizes, '.main'))],
    left: () => [h('p', null, 'You gave up your seat, so there are no prizes.'), h('div.buttons', null, btn('All right', prizes, '.main'))],
  }[v.stage]();
  screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, contestName(v)), keyed(btn('Back to the adventure', () => leave('/adventure'), '.quiet'), 'escape')), ...body));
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
    const deck = save.decks?.length > 1 ? ` with ${deckName(save)}` : '';
    const show = a => thing(a,
      a.slot && (a.worn || !a.broken) && btn(a.worn ? 'Take off' : 'Put on', () => act({ do: 'wear', id: a.id }), a.worn ? '.quiet' : '.main'),
      a.talks && btn('Use', async () => { await api('adventure/items', { do: 'use', id: a.id }); await leave(up); }, '.main'),
      a.broken && unless(btn(`Repair for ${a.repair} gold`, () => act({ do: 'repair', id: a.id }), '.main'), a.repair > save.gold));
    screen(h('div.sheet.wide', null,
      h('header.bar', null, h('h1', null, 'Items'), h('span', null, `${save.gold} gold · ${save.shards || 0} shards`), keyed(btn('Back', () => leave(up), '.quiet'), 'escape')),
      out.items.length ? null : h('p', null, 'Nothing yet. Shops in towns sell items, and some enemies carry them.'),
      worn.length > 0 && h('h2', null, deck ? `Worn${deck}` : 'Worn'), worn.length > 0 && h('div.things', null, ...worn.map(show)),
      rest.length > 0 && h('h2', null, 'In your bag'), rest.length > 0 && h('div.things', null, ...rest.map(show)),
      out.items.length > 0 && h('p.muted', null, 'Each deck remembers what you wear with it. If you lose a duel, something on your neck, body or feet can crack, and does nothing until it is repaired.')));
  }
  await act({ do: 'look' });
}

// ---- decks

async function deckScreen({ screen }, up) {
  let { save, out } = await api('adventure/deck', { look: true });
  const command = save.mode === 'Commander' && { leads: save.leads || [], cards: out.cards };
  screen(await deckEditor({
    title: deckName(save), owned: save.cards, deck: save.deck || [], loose: true, command, own: true, ...(command && { size: 100, exact: true }),
    back: saved => { if (saved && out.lacks) toast(`Saved, but not ready to play: ${out.lacks}`); return leave(up); },
    tools: ed => {
      const decks = save.decks || [{ name: 'First deck' }], at = save.pick || 0, full = decks.length >= 20;
      const turn = async body => { await ed.store(); await api('adventure/deck', body); await render(); };
      const sel = decks.length > 1 && h('select', { 'aria-label': 'Deck in use', title: 'The deck you play with', onchange: guard(async () => {
        try { await turn({ pick: +sel.value }); } catch (e) { sel.value = at; throw e; }
      }) }, ...decks.map((d, i) => h('option', { value: i, selected: i === at }, d.name)));
      const fresh = () => {
        if (full) { toast('You have 20 decks. Delete one first.'); return; }
        const d = dialog(h('h2', null, 'New deck'), h('p', null, 'All decks share your cards. You play with the deck that you picked last.'),
          h('div.buttons', null, btn('Start empty', () => { d.close(); return turn({ new: true }); }, '.main'), btn(`Copy ${decks[at].name}`, () => { d.close(); return turn({ pick: decks.length }); }), btn('Cancel', () => d.close(), '.quiet')));
      };
      return [sel, btn('All cards', async () => { await ed.store(); await go('/adventure/cards'); }), btn('New deck', fresh), btn('Rename', async () => { const name = prompt('Name of the deck', decks[at].name); if (name?.trim()) await turn({ name }); }, '.quiet'),
        decks.length > 1 && btn('Delete', async () => {
          if (!confirm(`Delete the deck ${decks[at].name}? You keep its cards.`)) return;
          ed.forget(); await api('adventure/deck', { drop: at }); await render();
        }, '.quiet')].filter(Boolean);
    },
    save: async (deck, leads) => { ({ save, out } = await api('adventure/deck', { deck, leads })); },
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
    { path: /^\/games(?:\/(kept|drafts|friends|solo|decks|adventure))?$/, show: pastGames, title: 'Past games' },
    { path: /^\/replay\/([\w-]+)$/, show: replay, title: 'Replay', up: '/games' },
    { path: /^\/watch\/([\w-]+)$/, show: watch, title: 'Watch a game' },
    { path: /^\/account$/, show: page => account(page, config), title: 'Your account' },
    { path: /^\/credits$/, show: credits, title: 'Credits' },
    { path: /^\/admin$/, show: admin, title: 'Admin' },
    { path: /^\/admin\/player\/([\w-]+)$/, show: admin, title: 'Player', up: '/admin' },
    { path: /^\/admin\/event\/([\w-]+)$/, show: adminDraft, title: 'Draft', up: '/admin' },
    { path: /^\/admin\/brew\/([\w-]+)$/, show: adminBrew, title: 'Deck', up: '/admin' },
    { path: /^\/friend$/, show: newLobby, title: 'Play with friends' },
    { path: /^\/friend\/(\w+)$/, show: friend, title: 'Play with friends' },
    { path: /^\/adventure$/, show: map, title: 'Adventure' },
    { path: /^\/adventures$/, show: adventures, title: 'Your adventures' },
    { path: /^\/adventure\/new$/, show: newAdventure, title: 'New adventure' },
    { path: /^\/world\/(\w+)$/, show: newAdventure, title: 'A shared world' },
    { path: /^\/adventure\/world$/, show: world, title: 'Shared world', up: '/adventure' },
    { path: /^\/adventure\/import$/, show: importAdventure, title: 'Import from Forge', up: '/' },
    { path: /^\/adventure\/deck$/, show: page => deckScreen(page, '/adventure'), title: 'Deck' },
    { path: /^\/adventure\/place\/(\d+)$/, show: stall, title: 'Shop', up: '/adventure' },
    { path: /^\/adventure\/quests$/, show: page => questLog(page, () => leave('/adventure'), () => go('/adventure/event')), title: 'Quests', up: '/adventure' },
    { path: /^\/adventure\/event$/, show: contest, title: 'Event', up: '/adventure' },
    { path: /^\/adventure\/items$/, show: page => items(page, '/adventure'), title: 'Items', up: '/adventure' },
    { path: /^\/adventure\/cards$/, show: collection, title: 'Your cards', up: '/adventure' },
  ], signIn);
  if (q.has('welcome')) rename((await api('me')).name, 'Welcome');
  if (q.get('signin') === 'failed') toast('Signing in with Google did not work. Please try again.');
})();
