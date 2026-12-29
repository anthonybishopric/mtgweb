// Playing against a friend: which deck to bring, and the code that brings two people together.
import { h, api, btn, toast, setting, setSetting } from './util.js';
import { go, leave } from './router.js';

const leadNames = l => (l || []).map(x => x.name).join(' and ');
const KINDS = {
  commander: ['Commander', 'Decks of 100 cards, 40 life'],
  regular: ['Drafted and starter decks', '20 life'],
  cube: ['Commander cube', 'Decks drafted from a cube, 40 life'],
};

export async function friend({ screen, current, onLeave }) {
  const [{ decks }, me, { mine, precons }, drafted] = await Promise.all([api('starters'), api('me'), api('brews'), api('decks')]);
  const draftName = d => `${leadNames(d.leads) || d.sets.join(', ')}, ${new Date(d.date).toLocaleDateString(undefined, { dateStyle: 'medium' })} (${d.games[0]} won, ${d.games[1]} lost)`;
  const drafts = cube => drafted.filter(d => d.kind === 'commander' === cube).map(d => ['event:' + d.id, draftName(d)]);
  // Groups of decks for each kind: [title, [[value, text], …]].
  const shelf = {
    commander: [['Your decks', mine.filter(d => !d.problem).map(d => ['brew:' + d.id, d.name])],
      ['Precons', precons.toSorted((a, b) => a.name.localeCompare(b.name)).map(p => ['precon:' + p.name, `${p.name} (${leadNames(p.leads)})`])]],
    regular: [['Drafted decks', drafts(false)], ['Other decks', [...(me.adventure ? [['adventure', 'Your adventure deck']] : []), ...Object.keys(decks).map(c => [c, c + ' starter'])]]],
    cube: [['Drafted decks', drafts(true)]],
  };
  const has = (kind, deck) => shelf[kind].some(([, l]) => l.some(([v]) => v === deck));
  const last = setting('friendDeck', '');
  let kind = Object.keys(KINDS).find(k => has(k, last)) || (mine.some(d => !d.problem) ? 'commander' : 'regular');

  const deck = h('select', { id: 'deck', onchange: () => { setSetting('friendDeck', deck.value); withdraw(); } });
  const none = h('p.muted'), kinds = h('div.starters');
  function choose(k) {
    kind = k;
    kinds.replaceChildren(...Object.entries(KINDS).map(([k, [name, what]]) => h('label.starter', null,
      h('input', { type: 'radio', name: 'kind', value: k, checked: k === kind, onchange: () => { withdraw(); choose(k); } }), h('b', null, name), h('span', null, what))));
    const groups = shelf[kind].filter(([, l]) => l.length);
    deck.replaceChildren(...groups.map(([t, l]) => h('optgroup', { label: t }, ...l.map(([v, text]) => h('option', { value: v }, text)))));
    const want = setting('friendDeck', '');
    if (has(kind, want)) deck.value = want;
    deck.hidden = !groups.length;
    const unfinished = mine.filter(d => d.problem).length;
    none.replaceChildren(...(kind === 'commander' ? [unfinished ? `${unfinished} of your decks cannot be played until ${unfinished > 1 ? 'they are' : 'it is'} finished. ` : '', h('a', { href: '/constructed' }, 'See or import Commander decks')]
      : groups.length ? [] : ['You have not drafted a deck from a cube yet. ', h('a', { href: '/commander' }, 'Draft one')]));
  }
  const picked = () => { if (!deck.value) throw new Error('choose a deck first'); return deck.value; };

  // Hosting. A code stands for the deck it was made with, and is taken back when that changes.
  const made = h('p', { role: 'status' });
  let mineOpen = null, timer = null;
  const stop = () => { clearInterval(timer); const c = mineOpen; mineOpen = timer = null; return c; };
  async function withdraw() {
    const c = stop();
    if (!c) return;
    made.textContent = 'You changed your deck, so get a new code.';
    const { game } = await api(`lobby/${c}/withdraw`, {}).catch(() => ({}));
    if (game && current()) { mineOpen = c; watch(c); } // too late: a friend has joined
  }
  function watch(c) {
    timer = setInterval(async () => {
      try {
        const { game } = await api('lobby/' + c);
        if (mineOpen === c && game && game !== 'starting') { stop(); await go('/game/' + game); }
      } catch (e) { if (mineOpen === c) { stop(); made.textContent = e.message; } }
    }, 1500);
  }
  async function host() {
    const deck = picked();
    stop(); // a new code replaces the old one
    const { code: c } = await api('lobby', { deck });
    if (!current()) { api(`lobby/${c}/withdraw`, {}).catch(() => {}); return; }
    mineOpen = c;
    made.replaceChildren('Your code is ', h('b.code', null, c), '. Waiting for your friend…');
    watch(c);
  }

  // Joining. If the host has another kind of deck, there is one to choose first.
  const code = h('input.code', { id: 'code', maxLength: 6, autocomplete: 'off', autocapitalize: 'characters', placeholder: 'ABC123' });
  const told = h('p', { role: 'status' });
  async function join() {
    const c = code.value.trim();
    if (!c) throw new Error('enter your friend’s code');
    const them = await api('lobby/' + encodeURIComponent(c) + '/host');
    if (them.kind !== kind) {
      await withdraw();
      choose(them.kind);
      told.textContent = `${them.name} is playing: ${KINDS[them.kind][0]}. Choose your deck above, then join again.`;
      toast('Choose a deck of the same kind');
      kinds.scrollIntoView({ block: 'center' });
      return;
    }
    const { game } = await api('lobby/join', { code: c, deck: picked() });
    await go('/game/' + game);
  }

  choose(kind);
  screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, 'Play against a friend'), btn('Back', () => leave('/'), '.quiet')),
    h('h2', null, 'Your deck'), kinds, h('label', { htmlFor: 'deck' }, 'Deck'), deck, none,
    h('h2', null, 'Host'), h('p.muted', null, 'You get a code for this deck. Give it to your friend, and the game starts when they join.'),
    h('div.buttons', null, btn('Get a code', host, '.main')), made,
    h('h2', null, 'Join'), h('label', { htmlFor: 'code' }, 'Your friend’s code'), h('div.buttons', null, code, btn('Join', join, '.main')), told));
  onLeave(() => { const c = stop(); if (c) api(`lobby/${c}/withdraw`, {}).catch(() => {}); });
}
