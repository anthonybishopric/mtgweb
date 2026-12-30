// What the person who runs the server sees: who plays, and what. Only looking.
import { h, api, btn, guard } from './util.js';
import { avatar } from './avatar.js';
import { count } from './decks.js';
import { go, back, render } from './router.js';

const time = t => {
  const s = (Date.now() - new Date(t)) / 1000;
  const text = s < 60 ? 'just now' : s < 3600 ? `${Math.floor(s / 60)} min ago` : s < 86400 ? `${Math.floor(s / 3600)} h ago` : new Date(t).toLocaleDateString(undefined, { dateStyle: 'medium' });
  return h('time', { title: new Date(t).toLocaleString() }, text);
};
const link = (text, path) => h('a', { href: path, onclick: guard(async e => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); await go(path); }) }, text);
const leadNames = l => (l || []).map(x => x.name).join(' and ');
const FOR = { adventure: 'Adventure', event: 'Draft match', brew: 'Constructed', friends: 'With friends', pod: 'Draft tournament' };
const STAGE = { draft: 'Picking', build: 'Building', play: 'Playing', over: 'Finished' };

function table(title, what, heads, rows) {
  return h('section', null, h('h2', null, title), what && h('p.muted', null, what),
    rows.length ? h('div.scroll', { tabIndex: 0, role: 'region', ariaLabel: title }, h('table.data', null, h('thead', null, h('tr', null, ...heads.map(x => h('th', { scope: 'col' }, x)))),
      h('tbody', null, ...rows.map(r => h('tr', null, ...r.map(c => h('td', null, c))))))) : h('p.muted', null, 'None yet.'));
}

const top = (title, l) => h('section', null, h('h2', null, title), l.length ? h('ol', null, ...l.map(x => h('li', null, h('span', null, x.name), h('b', null, x.count)))) : h('p.muted', null, 'None yet.'));

const upTo = (n, all) => all > n ? `The latest ${n} of ${all}.` : null;

/** Everything, or what there is of one player. */
export async function admin({ screen, title }, id) {
  const v = await api(id ? 'admin/player/' + id : 'admin');
  const t = v.totals, x = v.stats, solo = x?.solo.reduce((a, b) => a + b, 0), who = id && v.players[0];
  if (who) title(who.name);
  const owner = x => link(x.owner ?? x.name, '/admin/player/' + x.player);
  const own = id ? l => l.slice(1) : l => l; // one player's page need not say whose things they are
  screen(h('div.sheet.wide.admin', null,
    h('header.bar', null, h('h1', null, who ? who.name : 'Admin'), h('div.buttons', null, btn('Refresh', render), btn('Back', () => back(id ? '/admin' : '/'), '.quiet'))),
    who && h('div.hello', null, avatar(who.avatar, who.name), h('span', null, who.email || 'Guest', h('small', null, 'Joined ', time(who.created), ', last seen ', who.online ? 'now' : time(who.seen), ...(who.last ? [', last game ', time(who.last)] : [])))),
    t && h('dl.totals', null, ...[['Online now', v.online], ['Players', t.players], ['Signed up', t.accounts], ['Open lobbies', v.lobbies], ['Unfinished games', t.open], ['Finished games', t.over], ['Drafts', t.events], ['Constructed decks', t.brews]]
      .map(([k, n]) => h('div', null, h('dt', null, k), h('dd', null, n)))),
    x && h('dl.totals', null, ...[['New this week', x.newWeek], ['Active this week', x.activeWeek], ['Games in 24 hours', x.gamesDay], ['Games in 7 days', x.gamesWeek],
      ['Won against the computer', solo ? `${Math.round(100 * x.solo[0] / solo)}%` : '–', solo ? `${x.solo[0]} of ${solo} games in solo drafts` : 'No solo draft games yet']]
      .map(([k, n, more]) => h('div', { title: more }, h('dt', null, k), h('dd', null, n)))),
    x && h('div.tops', null, top('Games by kind', x.kinds.map(k => ({ ...k, name: FOR[k.name] || k.name }))), top('Most drafted', x.sets), top('Favorite commanders', x.commanders)),
    t && table('Players', upTo(v.players.length, t.players), ['', 'Name', 'Last game', 'Last seen', 'Email', 'Joined', 'Drafts', 'Decks', 'Games'],
      [...v.players].sort((a, b) => new Date(b.seen) - new Date(a.seen)).map(p => [avatar(p.avatar, p.name), link(p.name, '/admin/player/' + p.id), p.last ? time(p.last) : h('span.muted', null, 'None'), p.online ? h('b.on', null, 'Online') : time(p.seen), p.email || h('span.muted', null, 'Guest'), time(p.created), p.events, p.brews, p.games])),
    table('Games', 'Finished games are deleted after 30 days.' + (t && t.open + t.over > v.games.length ? ` ${upTo(v.games.length, t.open + t.over)}` : ''), ['Players', 'Kind', 'State', 'Last move'],
      v.games.map(g => [(g.players || []).map(n => n || 'computer').join(' vs '), FOR[g.for] || g.for, g.live ? h('b.on', null, 'Being played') : g.over ? 'Finished' : 'Unfinished', time(g.updated)])),
    table('Drafts', t && upTo(v.events.length, t.events), own(['Player', 'What', 'State', 'Matches', 'Games', 'Changed']),
      v.events.map(e => own([owner(e), link([leadNames(e.leads), (e.sets || []).join(', ')].filter(Boolean).join(' · ') || 'Draft', '/admin/event/' + e.id), STAGE[e.stage] + (e.friends ? ', with friends' : e.kind === 'sealed' ? ', sealed' : ''), `${e.won}–${e.lost}`, e.games.join('–'), time(e.updated)]))),
    table('Constructed decks', t && upTo(v.brews.length, t.brews), own(['Player', 'Deck', 'Format', 'Cards', 'Games', 'Changed']),
      v.brews.map(b => own([owner(b), link(b.name || 'Untitled', '/admin/brew/' + b.id), b.format === 'sixty' ? '60 cards' : 'Commander', b.size, b.record.join('–'), time(b.updated)])))));
}

const list = names => h('ul.names', null, ...Object.entries(count(names || [])).sort(([a], [b]) => a.localeCompare(b)).map(([n, k]) => h('li', null, `${k} ${n}`)));

function decks(l) {
  return l.map((d, i) => h('details', { open: i === 0 },
    h('summary', null, h('b', null, d.name || 'Untitled'), d.computer ? ' (computer)' : '', leadNames(d.leads) && `, ${leadNames(d.leads)}`, d.deck?.length ? `, ${d.deck.length} cards` : ', no deck yet'),
    d.deck?.length ? list(d.deck) : null,
    d.rest?.length ? [h('h3', null, d.deck?.length ? `Not played, ${d.rest.length} cards` : `Cards so far, ${d.rest.length}`), list(d.rest)] : null));
}

/** Everybody's deck in a draft. */
export async function adminDraft({ screen, title }, id) {
  const { event: e, decks: l } = await api('admin/event/' + id);
  const name = (e.sets || []).join(', ') || 'Draft';
  title(name);
  screen(h('div.sheet.wide.admin', null, h('header.bar', null, h('h1', null, name), btn('Back', () => back('/admin'), '.quiet')),
    h('p', null, 'Drafted by ', link(e.name, '/admin/player/' + e.player), `. ${STAGE[e.stage]}. Matches ${e.won}–${e.lost}, games ${e.games.join('–')}. Changed `, time(e.updated), '.'), ...decks(l)));
}

/** A constructed deck. */
export async function adminBrew({ screen, title }, id) {
  const b = await api('admin/brew/' + id);
  title(b.name);
  screen(h('div.sheet.wide.admin', null, h('header.bar', null, h('h1', null, b.name || 'Untitled'), btn('Back', () => back('/admin'), '.quiet')),
    h('p', null, 'Belongs to ', link(b.owner, '/admin/player/' + b.player), `. Games ${b.record.join('–')}.`), ...decks(b.decks),
    b.missing?.length ? h('p.muted', null, 'Not available here: ' + b.missing.join(', ')) : null));
}
