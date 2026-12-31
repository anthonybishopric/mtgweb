// How everybody at a draft does, for its own page and for past drafts, and marks
// that tell drafts with friends from those against the computer.
import { h } from './util.js';
import { pip } from './cards.js';
import { avatar, dress } from './avatar.js';

// The share of the games with a winner that were won, or nothing before the first.
export const rate = ([won, lost]) => won + lost ? Math.round(100 * won / (won + lost)) + '%' : '';
export const RATE = 'Games won, of those that somebody won';

const portrait = r => { const a = avatar(); dress(a, r.avatar || '', r.name); return a; };
const called = (r, you) => r.name + (you && r.you ? ' (you)' : '');

/**
 * A table of rows, the best first: name, you, person, here (or null if that does not
 * matter), avatar, colors, leads, won, lost and games.
 */
export const standings = rows => h('table.standings', null, h('thead', null, h('tr', null, h('th'), h('th', null, 'Player'), h('th', null, 'Matches'), h('th', null, 'Games'), h('th', { title: RATE }, 'Win rate'))),
  h('tbody', null, ...rows.map((r, i) => h('tr' + (r.you ? '.mine' : ''), null, h('td', null, String(i + 1)),
    h('td', null, h('span.one', null, portrait(r), h('span', null, called(r, true), ' ', ...[...(r.colors || '')].filter(c => 'WUBRG'.includes(c)).map(pip), !r.person ? h('small', null, ' computer') : r.here != null && h('small', null, r.here ? ' here' : ' away'),
      r.leads?.length > 0 && h('small', null, ' with ' + r.leads.map(l => l.name).join(' and '))))),
    h('td', null, `${r.won}–${r.lost}`), h('td', null, r.games.join('–')), h('td', null, rate(r.games) || '–')))));

/** The matches of a round: rows are the places of the two in the table, then wins, over and live. */
export const round = (rows, matches, i) => h('section', null, h('h3', null, `Round ${i + 1}`), h('ol.pairs', null, ...matches.map(m => {
  const one = k => h('span.one' + (!m.over ? '' : m.wins[k] > m.wins[1 - k] ? '.won' : '.lost'), null, portrait(rows[m.rows[k]]), h('span', null, called(rows[m.rows[k]], true)));
  return h('li' + (m.rows.some(k => rows[k].you) ? '.mine' : ''), null, one(0), h('b', { title: m.over ? 'Final' : m.live ? 'Playing now' : 'Not playing yet' }, m.over || m.wins[0] + m.wins[1] ? m.wins.join('–') : m.live ? 'playing' : 'vs'), one(1));
})));

const ROBOT = ['....#....', '....#....', '#########', '#..###..#', '#..###..#', '#########', '#.......#', '#########', '.........'];
const PEOPLE = ['..#...#..', '.###.###.', '.###.###.', '..#...#..', '.........', '.###.###.', '#########', '#########', '#########'];

/** Whether a draft was against the computer or with friends, as a picture and a word. */
export function mark(solo) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  svg.setAttribute('viewBox', '0 0 9 9');
  svg.setAttribute('aria-hidden', 'true');
  p.setAttribute('d', (solo ? ROBOT : PEOPLE).flatMap((r, y) => [...r].map((c, x) => c === '#' ? `M${x} ${y}h1v1h-1z` : '')).join(''));
  svg.append(p);
  return h('span.mark' + (solo ? '.solo' : ''), null, svg, solo ? 'Solo' : 'With friends');
}
