// Constructed decks, for Commander or of 60 cards: bringing them, fixing them, and playing them against the computer.
import { h, api, btn, guard, toast, setting, setSetting } from './util.js';
import { fetchFaces, face, printed, cardButton, pip } from './cards.js';
import { deckEditor, line, curve, count } from './decks.js';
import { playFriend } from './friend.js';
import { go, leave } from './router.js';

const leadNames = l => l.map(x => x.name).join(' and ');
const pips = colors => [...'WUBRG'].filter((_, i) => colors & 1 << i).map(pip);
const score = r => `${r[0]} won, ${r[1]} lost${r[2] ? `, ${r[2]} drawn` : ''}`;
const SORTS = [['Creature', 'Creatures'], ['Planeswalker', 'Planeswalkers'], ['Instant', 'Instants'], ['Sorcery', 'Sorceries'], ['Artifact', 'Artifacts'], ['Enchantment', 'Enchantments'], ['Battle', 'Battles'], ['Land', 'Lands']];

// What differs between the formats, by what decks have for their format: '' is Commander.
const FORMATS = {
  '': {
    home: '/constructed', title: 'Constructed Commander', kind: 'commander', size: 100, any: 'Any precon, as a surprise', shelf: 'Precons',
    about: 'Bring a deck of 100 cards and play it one on one against the computer, which can play any of your decks or a precon.',
    copy: n => `Copy one of ${n} precons`, search: 'Name or commander',
    source: 'Decks as they were sold. Where a card is not here yet, a similar popular one stands in.',
    list: '1 Atraxa, Praetors’ Voice\n1 Sol Ring\n1 Command Tower\n…', name: 'The commander’s name, if left empty',
  },
  sixty: {
    home: '/sixty', title: '60-card constructed', kind: 'sixty', size: 60, any: 'Any tournament deck, as a surprise', shelf: 'Standard tournament decks',
    about: 'Bring a deck of at least 60 cards, with up to four of each, and play it against the computer, which can play any of your decks or one from a tournament. Cards of every age are allowed.',
    copy: n => `Copy one of ${n} Standard tournament decks`, search: 'Name of a deck',
    source: 'What did well in Standard on Magic Online in November 2026, the most played kinds first. They are played without sideboards. Where a card is not here yet, another that such decks play stands in.',
    list: '4 Lightning Bolt\n4 Goblin Guide\n20 Mountain\n…', name: 'New deck, if left empty',
  },
};
const formatOf = d => FORMATS[d.format || ''];
/** The decks that anybody can play: { name, colors, note }. */
const stock = (format, { precons, listed }) => format ? listed.map(d => ({ ...d, note: `${d.event}, ${placed(d.place)}` })) : precons.map(p => ({ ...p, note: leadNames(p.leads) + ' · ' + p.year }));
const placed = n => n > 32 ? 'played' : n + (n % 100 > 10 && n % 100 < 14 ? 'th' : ['th', 'st', 'nd', 'rd'][n % 10] || 'th') + ' place';

/** The screens for constructed decks, drawn on a page of the router. */
export function brews({ screen, title: setTitle }) {
  async function list(format) {
    const f = FORMATS[format], all = await api('brews'), ready = stock(format, all), mine = all.mine.filter(d => (d.format || '') === format);
    const start = async body => { const b = await api('brews', { ...body, format }); await go('/constructed/' + b.id + (body.precon ? '' : '/edit')); };
    const box = h('input', { type: 'search', placeholder: f.search, 'aria-label': 'Search these decks', oninput: () => draw() });
    const shelf = h('ul.past');
    const draw = () => {
      const q = box.value.toLowerCase();
      shelf.replaceChildren(...ready.filter(p => (p.name + p.note).toLowerCase().includes(q)).map(p => h('li', null, h('button', { type: 'button', onclick: guard(() => start({ precon: p.name })) },
        h('span.what', null, h('b', null, p.name), h('small', null, [p.note, p.other && `${p.other} card${p.other > 1 ? 's' : ''} replaced`].filter(Boolean).join(' · '))), h('span.cost', null, ...pips(p.colors)), h('span.score', null, 'Copy')))));
    };
    draw();
    screen(h('div.sheet.mid', null, h('header.bar', null, h('h1', null, f.title), btn('Back', () => leave('/'), '.quiet')),
      h('p', null, f.about),
      h('div.buttons', null, btn('Import a deck', () => go(f.home + '/import'), '.main'), btn('Build one from nothing', () => start({}))),
      h('h2', null, 'Your decks'),
      mine.length ? h('ul.past', null, ...mine.map(d => h('li', null, h('button', { type: 'button', onclick: guard(() => go('/constructed/' + d.id)) },
        h('span.what', null, h('b', null, d.name), h('small', null, [leadNames(d.leads) !== d.name && leadNames(d.leads), d.problem ? `unfinished, ${d.size} cards` : null].filter(Boolean).join(' · '))),
        h('span.cost', null, ...pips(d.colors)), h('span.score', { title: 'Games won, lost and drawn' }, h('b', null, d.record.join('–')))))))
        : h('p.muted', null, 'None yet. Import one, or copy one of those below.'),
      h('details', { open: !mine.length }, h('summary', null, f.copy(ready.length)),
        h('p.muted', null, f.source), box, shelf)));
  }

  /** Importing: how to get the list out of elsewhere, and where to put it. */
  function add(format) {
    const f = FORMATS[format];
    const text = h('textarea', { id: 'list', rows: 12, spellcheck: false, placeholder: f.list });
    const name = h('input', { id: 'title', maxLength: 60, placeholder: f.name });
    screen(h('form.sheet.mid', { onsubmit: guard(async e => {
      e.preventDefault();
      const b = await api('brews', { text: text.value, name: name.value, format });
      toast(`Read ${b.size} cards${b.missing.length ? `, and ${b.missing.length} that are not here yet` : ''}`);
      await go('/constructed/' + b.id + (b.problem || b.missing.length ? '/edit' : ''), { replace: true });
    }) },
      h('header.bar', null, h('h1', null, 'Import a deck'), btn('Back', () => leave(f.home), '.quiet')),
      h('h2', null, 'From Moxfield'),
      h('ol.steps', null, h('li', null, 'Open your deck on Moxfield.'), h('li', null, 'Choose ', h('b', null, 'More'), ', then ', h('b', null, 'Export'), '.'),
        h('li', null, 'Choose ', h('b', null, 'Copy Plain Text'), '. The other formats work too.'), h('li', null, 'Paste it below.')),
      h('p.muted', null, 'From Archidekt, the link to a public deck is enough. A list from anywhere else works if each line is a number and a name. Sideboards and maybeboards are left out.'),
      h('label', { htmlFor: 'list' }, 'Your list, or an Archidekt link'), text,
      h('label', { htmlFor: 'title' }, 'Name of the deck'), name,
      h('div.buttons', null, h('button.main', { type: 'submit' }, 'Import'))));
    text.focus();
  }

  async function open(id) {
    const [b, all] = await Promise.all([api('brew/' + id), api('brews')]);
    const f = formatOf(b), ready = stock(b.format || '', all), mine = all.mine.filter(d => formatOf(d) === f);
    const foeKey = b.format ? 'foeSixty' : 'foe';
    setTitle(b.name);
    const main = count(b.deck), names = Object.keys(main);
    await fetchFaces([...names, ...b.leads.map(l => l.name)]);
    const kind = n => SORTS.findIndex(([t]) => face(n).types.includes(t));
    const by = (a, c) => (face(a).cmc - face(c).cmc) || a.localeCompare(c);
    const foe = h('select', { id: 'foe', onchange: () => setSetting(foeKey, foe.value) }, h('option', { value: '' }, f.any),
      h('optgroup', { label: 'Your decks' }, ...mine.filter(d => !d.problem).map(d => h('option', { value: d.id }, d.id === id ? `${d.name} (this deck)` : d.name))),
      h('optgroup', { label: f.shelf }, ...ready.toSorted((a, c) => a.name.localeCompare(c.name)).map(p => h('option', { value: 'precon:' + p.name }, p.leads ? `${p.name} (${leadNames(p.leads)})` : p.name))));
    foe.value = setting(foeKey, '');
    if (foe.selectedIndex < 0) foe.value = '';
    const enter = game => go('/game/' + game, { back: '/constructed/' + id });
    const games = b.games.filter(g => g.result).toReversed();
    screen(h('div.sheet.wide', null, h('header.bar', null, h('h1', null, b.name), btn('Back', () => leave(f.home), '.quiet')),
      h('div.brew', null,
        b.leads.length > 0 && h('div.grid', null, ...b.leads.map(l => cardButton(printed(face(l.name), b.art[l.name]), {}))),
        h('div', null,
          b.problem ? h('p.dear', null, `This deck cannot be played yet: ${b.problem}.`) : h('p', null, `Games: ${score(b.record)}.`),
          b.open && h('div.buttons', null, btn('Return to the game', () => enter(b.open), '.main')),
          !b.problem && h('label', { htmlFor: 'foe' }, 'The computer plays'), !b.problem && foe,
          h('div.buttons', null, !b.problem && btn(b.open ? 'Start another game' : 'Play', async () => enter((await api(`brew/${id}/play`, { foe: foe.value })).out.game), b.open ? '' : '.main'),
            btn(b.problem ? 'Fix this deck' : 'Edit', () => go(`/constructed/${id}/edit`), b.problem ? '.main' : ''),
            !b.problem && btn('Play a friend', () => playFriend(f.kind, 'brew:' + id)),
            btn('Delete', async () => { if (confirm(`Delete ${b.name} for good?`)) { await api(`brew/${id}/delete`, {}); await leave(f.home); } }, '.quiet')),
          games.length ? h('details', null, h('summary', null, 'Games played'), h('ol.matches', null, ...games.map(g => h('li', null, h('b', null, g.foe), h('span', null, g.result))))) : null)),
      names.length ? h('div', null, curve(main)) : null,
      h('div.kinds', null, ...SORTS.map(([, many], i) => [many, names.filter(n => kind(n) === i).sort(by)]).filter(([, l]) => l.length)
        .map(([t, l]) => h('section', null, h('h3', null, `${t}, ${l.reduce((n, x) => n + main[x], 0)}`), h('ul.cards', null, ...l.map(n => line(n, main[n], null, null, b.art[n]))))))));
  }

  async function edit(id) {
    const b = await api('brew/' + id);
    screen(await deckEditor({
      title: 'Edit deck', deck: b.deck, size: formatOf(b).size, art: b.art, saveText: 'Save',
      command: b.format ? null : { leads: b.leads, cards: b.cards },
      find: { cards: b.cards, name: b.name, missing: b.missing, search: async (q, colors, not) => (await api('cards', { q, colors, not, format: b.format })).cards },
      save: (deck, leads, { name, missing }) => api('brew/' + id, { name, deck, leads, missing }),
      back: () => go('/constructed/' + id, { replace: true }),
    }));
  }

  return { list, add, open, edit };
}
