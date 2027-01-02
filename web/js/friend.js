// Playing with friends: a lobby for two to four, where everybody chooses a deck and says they are ready.
import { h, api, btn, guard, toast, setting, setSetting } from './util.js';
import { go, leave } from './router.js';
import { avatar, dress } from './avatar.js';
import { quitLobby } from './quit.js';

const leadNames = l => (l || []).map(x => x.name).join(' and ');
const KINDS = {
  commander: ['Commander', 'Decks of 100 cards, 40 life'],
  sixty: ['60-card constructed', 'Your own or tournament decks, 20 life'],
  regular: ['Drafted and starter decks', '20 life'],
  cube: ['Commander cube', 'Decks drafted from a cube, 40 life'],
  draft: ['Draft together', 'Up to eight people, the computer in the other seats, then a tournament'],
};

export async function friend({ screen, current, onLeave, title }, code) {
  const [{ decks }, player, { mine: brews, precons, listed }, drafted, sets, cubes] = await Promise.all([api('starters'), api('me'), api('brews'), api('decks'), api('sets'), api('cubes')]);
  const draftName = d => `${leadNames(d.leads) || d.sets.join(', ')}, ${new Date(d.date).toLocaleDateString(undefined, { dateStyle: 'medium' })} (${d.games[0]} won, ${d.games[1]} lost)`;
  const drafts = cube => drafted.filter(d => d.kind === 'commander' === cube).map(d => ['event:' + d.id, draftName(d)]);
  const own = format => brews.filter(d => !d.problem && (d.format || '') === format).map(d => ['brew:' + d.id, d.name]);
  // Groups of decks for each kind: [title, [[value, text], …]].
  const shelf = {
    commander: [['Your decks', own('')],
      ['Precons', precons.toSorted((a, b) => a.name.localeCompare(b.name)).map(p => ['precon:' + p.name, `${p.name} (${leadNames(p.leads)})`])]],
    sixty: [['Your decks', own('sixty')], ['Standard tournament decks', listed.map(d => ['listed:' + d.name, d.name])]],
    regular: [['Drafted decks', drafts(false)], ['Other decks', [...(player.adventure ? [['adventure', 'Your adventure deck']] : []), ...Object.keys(decks).map(c => [c, c + ' starter'])]]],
    cube: [['Drafted decks', drafts(true)]],
    draft: [],
  };
  const has = (kind, deck) => shelf[kind].some(([, l]) => l.some(([v]) => v === deck));
  // The last deck of each kind that somebody chose here.
  const chosen = setting('friendDecks', {});

  let now = null, asked = null, ws = null, over = false, again = null, retry = 500;
  const mine = () => now.seats[now.you], others = () => now.seats.filter((x, i) => x && i !== now.you);
  const say = async body => show(await api('lobby/' + code, body));
  /** Changes what is played, after which everybody has to say again that they are ready. */
  const change = body => {
    const l = others().filter(x => x.ready).map(x => x.name);
    if (l.length && !confirm(`${new Intl.ListFormat('en').format(l)} ${l.length > 1 ? 'are' : 'is'} ready, and would have to come back and say so again. Change it?`)) { over || show(now); return; }
    return say(body);
  };

  const link = h('input', { id: 'link', readOnly: true, value: `${location.origin}/friend/${code}`, onfocus: () => link.select() });
  const invite = h('section.invite', null, h('label', { htmlFor: 'link' }, 'Send your friends this link'), h('div.buttons', null, link,
    btn('Copy link', async () => {
      try { await navigator.clipboard.writeText(link.value); toast('Copied the link'); } catch { link.focus(); throw new Error('copy the selected link yourself'); }
    }, '.main'),
    navigator.share && matchMedia('(pointer: coarse)').matches && btn('Share', () => navigator.share({ title: now.title, url: link.value }).catch(() => {}))));

  const radios = Object.entries(KINDS).map(([k, [name, what]]) => {
    const input = h('input', { type: 'radio', name: 'kind', value: k, onchange: guard(async () => {
      asked = k;
      try { await change({ kind: k }); } finally { asked = null; if (now) radios.forEach(r => { r.input.checked = r.k === now.kind; }); }
    }) });
    return { k, input, el: h('label.starter', null, input, h('b', null, name), h('span', null, what)) };
  });
  const box = key => {
    const e = h('input', { type: 'checkbox', id: key, onchange: guard(async () => {
      const want = asked = e.checked;
      try { await change({ [key]: want }); } finally { asked = null; if (now) e.checked = !!now[key]; }
    }) });
    return e;
  };
  const long = box('long'), friendly = box('friendly');
  const deck = h('select', { id: 'deck', onchange: () => { chosen[now.kind] = deck.value; setSetting('friendDecks', chosen); } });
  const deckLabel = h('label', { htmlFor: 'deck' }, 'Your deck'), note = h('p.muted');
  // What to draft, which is the same for all.
  const of = h('select', { id: 'of', onchange: guard(() => change({ of: of.value })) }, h('optgroup', { label: 'Commander cubes' }, ...cubes.map(c => h('option', { value: c.code }, c.name))),
    h('optgroup', { label: 'Sets' }, ...sets.map(x => h('option', { value: x.code }, `${x.name}, ${x.date.slice(0, 4)}`))));
  const ofLabel = h('label', { htmlFor: 'of' }, 'What to draft');
  const canPlay = () => now.kind === 'draft' ? !!now.of : deck.options.length > 0;
  function stock(kind) {
    of.hidden = ofLabel.hidden = kind !== 'draft';
    if (kind === 'draft') {
      deck.replaceChildren();
      deck.hidden = deckLabel.hidden = true;
      note.replaceChildren((now.sealed ? 'Everybody opens six packs. ' : '') + 'The computer takes the seats that are left at the table of eight. Everybody builds a deck, and then plays three rounds.');
      return;
    }
    const groups = shelf[kind].filter(([, l]) => l.length);
    deck.replaceChildren(...groups.map(([t, l]) => h('optgroup', { label: t }, ...l.map(([v, text]) => h('option', { value: v }, text)))));
    if (has(kind, chosen[kind])) deck.value = chosen[kind];
    deck.hidden = deckLabel.hidden = !groups.length;
    const format = kind === 'sixty' ? kind : '', unfinished = brews.filter(d => d.problem && (d.format || '') === format).length;
    note.replaceChildren(...(kind === 'commander' || kind === 'sixty' ? [unfinished ? `${unfinished} of your decks cannot be played until ${unfinished > 1 ? 'they are' : 'it is'} finished. ` : '', h('a', { href: format ? '/sixty' : '/constructed' }, format ? 'See or import decks of 60 cards' : 'See or import Commander decks')]
      : groups.length ? [] : ['You have not drafted a deck from a cube yet. ', h('a', { href: '/commander' }, 'Draft one')]));
  }

  const readyBtn = btn('I’m ready', () => say({ ready: { deck: mine().ready && !starts() ? '' : now.kind === 'draft' ? 'draft' : deck.value } }), '.main');
  /** Whether pressing the button starts the game, because everybody else is ready. */
  const starts = () => (slow() ? others().length + 1 === now.seats.length : others().length > 0 || now.kind === 'draft') && others().every(x => x.ready);
  // People get ready for a long draft at different times, so somebody says when it starts.
  const slow = () => now.kind === 'draft' && now.long;
  const startBtn = btn('Start', () => say({ start: true })), startNote = h('span.muted'), startRow = h('div.buttons', { hidden: true }, startBtn, startNote);
  const later = h('p', { hidden: true, role: 'status' });
  const seats = h('div.seats', { role: 'status' });
  function chair(x, i) {
    if (!x) return h('div.seat.empty', null, h('b', null, 'Empty seat'), h('span', null, now.kind === 'draft' ? 'Anyone with the link can sit here, or the computer plays' : 'Anyone with the link can sit here'));
    const face = avatar(), me = i === now.you;
    dress(face, x.avatar, x.name);
    const what = me ? x.ready ? starts() && others().length ? 'Everybody is ready' : others().length ? 'Waiting for the others' : 'Waiting for your friends' : now.kind === 'draft' ? others().length ? 'Press ready when you know what to draft' : 'Wait for friends, or start with the computer' : deck.options.length ? 'Choose a deck, then press ready' : 'You have no deck of this kind'
      : !x.here ? x.ready ? now.long ? 'Ready' : 'Ready, but away from this page' : 'Away from this page' : x.ready ? 'Ready' : now.kind === 'draft' ? 'Not ready yet' : 'Choosing a deck';
    return h('div.seat' + (x.ready ? '.sure' : ''), null, h('b', null, x.name + (me ? ' (you)' : '')), h('span', null, what), me ? readyBtn : !x.here && btn('Free this seat', () => say({ free: i }), '.quiet'), face);
  }
  const playing = h('div.buttons', null, btn('Return to the game', () => enter(now.game), '.main'), h('span.muted', null, 'Your game is still going.'));
  const busy = h('p.muted', null, 'The others are in a game. You can choose a deck when it is over.');
  const longName = h('b'), longWhat = h('span'), toDraft = h('div.buttons', { hidden: true }, btn('Go to your draft', () => go('/pod/' + now.pod)), h('span.muted', null, 'You are in a draft that began here.'));
  const enter = game => go('/game/' + game, { back: location.pathname });

  let last = '';
  function show(v) {
    if (over || !current()) return;
    last = JSON.stringify(v);
    if (v.t === 'draft') { stop(); go('/pod/' + v.pod, { replace: true }).catch(e => toast(e.message)); return; }
    if (v.t !== 'lobby') { shut(v); return; }
    const was = now;
    now = v;
    title(v.title);
    heading.textContent = v.title;
    kinds.hidden = !!v.inn;
    if (v.game && was && was.game !== v.game) { enter(v.game).catch(e => toast(e.message)); return; }
    if (v.pod && was && was.pod !== v.pod) { go('/pod/' + v.pod).catch(e => toast(e.message)); return; }
    if (v.kind === 'draft' && !v.of && !asked && v.you === v.seats.findIndex(Boolean)) guard(say)({ of: setting('friendOf', sets[0].code) });
    if (v.of) { of.value = v.of; if (!v.inn) setSetting('friendOf', v.of); }
    if (was?.of && was.of !== v.of && document.activeElement !== of) toast(`Now to draft: ${of.selectedOptions[0]?.textContent}`);
    of.disabled = !!(v.game || v.busy || v.inn);
    longName.textContent = 'Longplay';
    longWhat.textContent = v.kind === 'draft' ? 'Take as long as you like for every pick and game, even days. Packs line up for you, so you can make several picks at once. Otherwise there is a clock, and all pick together.' : 'Play when you have time, even over days. Nobody loses because they are away.';
    toDraft.hidden = !v.pod;
    if (was?.kind !== v.kind) {
      if (!v.inn) setSetting('friendKind', v.kind);
      stock(v.kind);
      if (was && asked !== v.kind) toast(`The game is now ${KINDS[v.kind][0]}`);
    }
    if (was && !was.long !== !v.long && asked !== !!v.long) toast(`Longplay is now ${v.long ? 'on' : 'off'}`);
    if (was && !was.friendly !== !v.friendly && asked !== !!v.friendly) toast(`The first mulligan is ${v.friendly ? 'now free' : 'no longer free'}`);
    long.checked = !!v.long;
    friendly.checked = !!v.friendly;
    const going = !!(v.game || v.busy), ready = mine().ready, n = others().length + 1;
    long.disabled = friendly.disabled = going;
    radios.forEach(r => { r.input.checked = r.k === v.kind; r.input.disabled = going || !!v.inn; });
    invite.hidden = n === v.seats.length;
    quit.textContent = n > 1 ? 'Leave or close' : 'Close lobby';
    deck.disabled = ready || going;
    readyBtn.textContent = starts() ? v.kind === 'draft' ? n === v.seats.length ? v.sealed ? 'Start the tournament' : 'Start the draft' : `Start with ${v.seats.length - n} computer player${v.seats.length - n > 1 ? 's' : ''}` : `Start with ${n} players` : ready ? 'Not ready after all' : 'I’m ready';
    readyBtn.classList.toggle('main', !ready || starts());
    readyBtn.disabled = !canPlay();
    const rest = v.seats.length - n;
    startRow.hidden = going || !slow() || !rest || !others().every(x => x.ready);
    startBtn.disabled = !canPlay();
    startBtn.textContent = n > 1 ? `Start now with ${n} people` : 'Start now, alone with the computer';
    startNote.textContent = `The computer takes the other ${rest > 1 ? rest + ' seats' : 'seat'}. Nobody can join after that.`;
    later.hidden = going || !v.long || !ready;
    later.textContent = `You can close this page now. ${v.kind === 'draft' ? 'The draft' : 'The game'} will be behind the same link, and on your home page, once it has started.`;
    // One empty chair is enough to show that there is room.
    const free = v.seats.indexOf(null);
    const held = document.activeElement === readyBtn;
    const order = [...v.seats.keys()].sort((a, b) => (b === v.you) - (a === v.you) || !v.seats[a] - !v.seats[b] || a - b); // your own first
    seats.replaceChildren(...order.filter(i => v.seats[i] || i === free).map(i => chair(v.seats[i], i)));
    if (held) readyBtn.focus();
    playing.hidden = !v.game;
    busy.hidden = !v.busy;
    seats.hidden = going;
  }

  function shut({ t: why, title: what, in: who, again: can, by, mine }) {
    title(what);
    stop();
    screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, ({ full: 'This lobby is full', started: 'This draft has started' })[why] || 'This lobby has closed')),
      h('p', null, ({ full: 'Everybody who fits is in it already.', started: `This link was for “${what}”. ${new Intl.ListFormat('en').format(who || [])} ${who?.length > 1 ? 'have' : 'has'} begun, so nobody else can join, but you can open a lobby of your own.` })[why] || (can ? `${by || mine ? `${by || 'You'} closed “${what}”.` : `“${what}” is closed, or nobody came back to it for a long time.`} You can open it again, with the same link.` : 'Somebody closed it, or nobody came back for a long time. It can’t be reopened any more, but you can open a lobby of your own.')),
      h('div.buttons', null, can && btn('Reopen it', () => reopen(code), '.main'), btn('Open your own lobby', () => go('/friend', { replace: true }), can ? '' : '.main'), why === 'full' && btn('Try again', () => go(location.pathname)), btn('Back', () => leave('/'), '.quiet'))));
  }

  const lost = h('p.dear', { role: 'status', hidden: true }, 'Reconnecting…');
  function connect() {
    clearTimeout(again);
    again = null;
    const s = ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/lobby/${code}`);
    s.onmessage = e => { if (s !== ws) return; retry = 500; lost.hidden = true; show(JSON.parse(e.data)); };
    s.onclose = () => { if (s === ws && !over) { lost.hidden = false; again = setTimeout(connect, retry); retry = Math.min(retry * 2, 8000); } };
  }
  // A phone drops connections while another app is in front, and may not say so.
  const back = () => { if (!document.hidden && !over) { const s = ws; connect(); s.close(); } };
  // A connection can also die without a word, so this asks how things are now and then.
  const poll = setInterval(async () => {
    if (document.hidden || over) return;
    const v = await api('lobby/' + code, { look: true }).catch(() => null), had = last;
    if (!v || over || JSON.stringify(v) === had) return;
    setTimeout(() => { // unless the connection was about to say so
      if (over || last !== had) return;
      const s = ws;
      connect();
      s?.close();
      show(v);
    }, 500);
  }, 4000);
  function stop() { over = true; clearInterval(poll); clearTimeout(again); ws?.close(); document.removeEventListener('visibilitychange', back); }

  const heading = h('h1');
  const quit = btn('Close', async () => {
    if (!await quitLobby(code, others().map(x => x.name), now.inn)) return;
    stop();
    await leave('/');
  }, '.quiet');
  const kinds = h('div', null, h('p.muted', null, 'Two to four can play, or up to eight draft. Anyone here can change this.'), h('div.starters', null, ...radios.map(r => r.el)));
  const first = await api(`lobby/${code}/enter`, {});
  if (!current()) { stop(); return; }
  if (first.t !== 'lobby') { show(first); return; }
  // Who opened the lobby begins with what to play, and who was invited with being ready for it.
  const settings = [h('h2', null, 'What to play'), kinds,
    h('label.starter.long', null, long, longName, longWhat),
    h('label.starter.long', null, friendly, h('b', null, 'Free first mulligan'), h('span', null, 'Your first new hand costs no card. With three or four players in a game, it never does.')), ofLabel, of];
  const choice = [deckLabel, deck, note, toDraft], sitting = [seats, later, startRow, playing, busy];
  screen(h('div.sheet.mid.lobby', null, h('header.bar', null, heading,
    btn('Back', async () => { stop(); await leave('/'); }), // which keeps one's seat
    quit),
  lost, ...(first.you === first.seats.findIndex(Boolean) ? [invite, ...settings, ...choice, ...sitting] : [...choice, ...sitting, invite, ...settings])));
  onLeave(stop);
  document.addEventListener('visibilitychange', back);
  show(first);
  connect();
}

/** Opens a closed lobby again and goes there. */
async function reopen(code) {
  await api(`lobby/${code}/reopen`, {});
  await go('/friend/' + code);
}

/** Opens a lobby for a game, or goes to the one that somebody is in already. */
export async function newLobby({ current }) {
  const last = setting('friendKind', 'commander'), kind = last === 'draft' ? 'commander' : last;
  const { code } = await api('lobby', { kind, of: setting('friendOf', '') });
  if (current()) await go('/friend/' + code, { replace: true });
}

/** Opens a lobby to draft. */
export async function draftFriends() {
  const { code } = await api('lobby', { kind: 'draft', of: setting('friendOf', ''), set: true });
  await go('/friend/' + code);
}

/** Opens a lobby to play a deck of one's own. */
export async function playFriend(kind, deck) {
  setSetting('friendDecks', { ...setting('friendDecks', {}), [kind]: deck });
  const { code } = await api('lobby', { kind, set: true });
  await go('/friend/' + code);
}
