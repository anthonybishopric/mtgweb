// Playing against a friend: a lobby that both see, where they choose decks and say they are ready.
import { h, api, btn, guard, toast, setting, setSetting } from './util.js';
import { go, leave } from './router.js';
import { avatar, dress } from './avatar.js';

const leadNames = l => (l || []).map(x => x.name).join(' and ');
const KINDS = {
  commander: ['Commander', 'Decks of 100 cards, 40 life'],
  sixty: ['60-card constructed', 'Your own or tournament decks, 20 life'],
  regular: ['Drafted and starter decks', '20 life'],
  cube: ['Commander cube', 'Decks drafted from a cube, 40 life'],
};

export async function friend({ screen, current, onLeave }, code) {
  const [{ decks }, player, { mine: brews, precons, listed }, drafted] = await Promise.all([api('starters'), api('me'), api('brews'), api('decks')]);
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
  };
  const has = (kind, deck) => shelf[kind].some(([, l]) => l.some(([v]) => v === deck));
  // The last deck of each kind that somebody chose here.
  const chosen = setting('friendDecks', {});

  let now = null, asked = null, ws = null, over = false, again = null, retry = 500;
  const mine = () => now.seats[now.you], theirs = () => now.seats[1 - now.you];
  const say = async body => show(await api('lobby/' + code, body));

  const link = h('input', { id: 'link', readOnly: true, value: `${location.origin}/friend/${code}`, onfocus: () => link.select() });
  const invite = h('section.invite', null, h('label', { htmlFor: 'link' }, 'Send your friend this link'), h('div.buttons', null, link,
    btn('Copy link', async () => {
      try { await navigator.clipboard.writeText(link.value); toast('Copied the link'); } catch { link.focus(); throw new Error('copy the selected link yourself'); }
    }, '.main'),
    navigator.share && matchMedia('(pointer: coarse)').matches && btn('Share', () => navigator.share({ title: 'Play Magic with me', url: link.value }).catch(() => {}))));

  const radios = Object.entries(KINDS).map(([k, [name, what]]) => {
    const input = h('input', { type: 'radio', name: 'kind', value: k, onchange: guard(async () => {
      asked = k;
      try { await say({ kind: k }); } finally { asked = null; if (now) radios.forEach(r => { r.input.checked = r.k === now.kind; }); }
    }) });
    return { k, input, el: h('label.starter', null, input, h('b', null, name), h('span', null, what)) };
  });
  const long = h('input', { type: 'checkbox', id: 'long', onchange: guard(async () => {
    const want = asked = long.checked;
    try { await say({ long: want }); } finally { asked = null; if (now) long.checked = !!now.long; }
  }) });
  const deck = h('select', { id: 'deck', onchange: () => { chosen[now.kind] = deck.value; setSetting('friendDecks', chosen); } });
  const deckLabel = h('label', { htmlFor: 'deck' }, 'Your deck'), note = h('p.muted');
  function stock(kind) {
    const groups = shelf[kind].filter(([, l]) => l.length);
    deck.replaceChildren(...groups.map(([t, l]) => h('optgroup', { label: t }, ...l.map(([v, text]) => h('option', { value: v }, text)))));
    if (has(kind, chosen[kind])) deck.value = chosen[kind];
    deck.hidden = deckLabel.hidden = !groups.length;
    const format = kind === 'sixty' ? kind : '', unfinished = brews.filter(d => d.problem && (d.format || '') === format).length;
    note.replaceChildren(...(kind === 'commander' || kind === 'sixty' ? [unfinished ? `${unfinished} of your decks cannot be played until ${unfinished > 1 ? 'they are' : 'it is'} finished. ` : '', h('a', { href: format ? '/sixty' : '/constructed' }, format ? 'See or import decks of 60 cards' : 'See or import Commander decks')]
      : groups.length ? [] : ['You have not drafted a deck from a cube yet. ', h('a', { href: '/commander' }, 'Draft one')]));
  }

  const readyBtn = btn('I’m ready', () => say({ ready: { deck: mine().ready ? '' : deck.value } }), '.main');
  const me = h('div.seat', null, h('b'), h('span'), readyBtn), friendReady = h('button', { type: 'button', disabled: true });
  const them = h('div.seat', null, h('b'), h('span'), friendReady);
  const myFace = avatar(), theirFace = avatar();
  me.append(myFace);
  them.append(theirFace);
  const seats = h('div.seats', { role: 'status' }, me, them);
  const playing = h('div.buttons', null, btn('Return to the game', () => enter(now.game), '.main'), h('span.muted', null, 'Your game is still going.'));
  const enter = game => go('/game/' + game, { back: location.pathname });

  function show(v) {
    if (over || !current()) return;
    if (v.t !== 'lobby') { shut(v.t); return; }
    const was = now;
    now = v;
    if (v.game && was && was.game !== v.game) { enter(v.game).catch(e => toast(e.message)); return; }
    if (was?.kind !== v.kind) {
      setSetting('friendKind', v.kind);
      stock(v.kind);
      if (was && asked !== v.kind) toast(`${theirs()?.name || 'Your friend'} switched to ${KINDS[v.kind][0]}`);
    }
    if (was && !was.long !== !v.long && asked !== !!v.long) toast(`${theirs()?.name || 'Your friend'} turned the long game ${v.long ? 'on' : 'off'}`);
    long.checked = !!v.long;
    long.disabled = !!v.game;
    const f = theirs(), ready = mine().ready;
    radios.forEach(r => { r.input.checked = r.k === v.kind; r.input.disabled = !!v.game; });
    invite.hidden = !!f;
    deck.disabled = ready || !!v.game;
    me.classList.toggle('sure', ready);
    me.children[0].textContent = mine().name + ' (you)';
    dress(myFace, mine().avatar, mine().name);
    theirFace.style.visibility = f ? '' : 'hidden';
    if (f) dress(theirFace, f.avatar, f.name);
    me.children[1].textContent = ready ? f?.ready ? 'Starting…' : f ? `Waiting for ${f.name}` : 'Waiting for your friend' : deck.options.length ? 'Choose a deck, then press ready' : 'You have no deck of this kind';
    readyBtn.textContent = ready ? 'Not ready after all' : 'I’m ready';
    readyBtn.classList.toggle('main', !ready);
    readyBtn.disabled = !ready && !deck.options.length;
    them.classList.toggle('sure', !!f?.ready);
    them.classList.toggle('empty', !f);
    them.children[0].textContent = f ? f.name : 'Your friend';
    them.children[1].textContent = !f ? 'Not here yet' : !f.here ? f.ready ? 'Ready, but away from this page' : 'Away from this page' : f.ready ? 'Waiting for you' : 'Choosing a deck';
    friendReady.textContent = f?.ready ? 'Ready' : 'Not ready yet';
    playing.hidden = !v.game;
    seats.hidden = !!v.game;
  }

  function shut(why) {
    stop();
    screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, why === 'full' ? 'This lobby is full' : 'This lobby has closed')),
      h('p', null, why === 'full' ? 'Two people are already in it, and games are for two for now.' : 'Everybody left it, or the server has been updated since.'),
      h('div.buttons', null, btn('Open your own lobby', () => go('/friend', { replace: true }), '.main'), why === 'full' && btn('Try again', () => go(location.pathname)), btn('Back', () => leave('/'), '.quiet'))));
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
  function stop() { over = true; clearTimeout(again); ws?.close(); document.removeEventListener('visibilitychange', back); }

  const first = await api(`lobby/${code}/enter`, {});
  if (!current()) return;
  if (first.t !== 'lobby') { shut(first.t); return; }
  screen(h('div.sheet.mid.lobby', null, h('header.bar', null, h('h1', null, 'Play against a friend'),
    btn('Leave', async () => { stop(); await api(`lobby/${code}/leave`, {}); await leave('/'); }, '.quiet')),
  lost, invite, h('h2', null, 'What to play'), h('p.muted', null, 'Either of you can change this.'), h('div.starters', null, ...radios.map(r => r.el)),
  h('label.starter.long', null, long, h('b', null, 'Long game'), h('span', null, 'Play when you both have time, even over days. Nobody can claim the win because the other is away.')),
  deckLabel, deck, note, seats, playing));
  onLeave(stop);
  document.addEventListener('visibilitychange', back);
  show(first);
  connect();
}

/** Opens a lobby, or goes to the one that somebody is in already. */
export async function newLobby({ current }) {
  const { code } = await api('lobby', { kind: setting('friendKind', 'commander') });
  if (current()) await go('/friend/' + code, { replace: true });
}

/** Opens a lobby to play a deck of one's own. */
export async function playFriend(kind, deck) {
  setSetting('friendDecks', { ...setting('friendDecks', {}), [kind]: deck });
  const { code } = await api('lobby', { kind, set: true });
  await go('/friend/' + code);
}
