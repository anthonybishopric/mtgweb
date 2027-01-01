// Quests: what they have to say, the line about the one that is followed, and the log of them.
import { h, api, btn } from './util.js';
import { keyed } from './keys.js';

const DYES = { red: '#ff6b5e', green: '#7fd67f', blue: '#7db7ff', cyan: '#6fe0e0', magenta: '#ff8ae0', purple: '#c99bff', violet: '#c99bff', yellow: '#ffe066', gold: '#ffd75e', orange: '#ffab5e', gray: '#a9b3b8', grey: '#a9b3b8', white: '#fff', black: '#a9b3b8' };
const MARK = /\{(\/|[A-Za-z]+)(?:=([^{}]*))?\}|\[(\*|\/|i|[A-Z]+|)\]/g;

/** Text with the marks that Forge writes into it, such as {COLOR=red}blood{ENDCOLOR} or [RED]note[]. Other brackets are text. */
export function rich(text) {
  const out = [];
  let at = 0, color = '', slant = false, bold = false, bow = false;
  const put = s => {
    if (!s) return;
    if (!color && !slant && !bold && !bow) { out.push(s); return; }
    const x = h(slant ? 'em' : bold ? 'strong' : 'span', null, s);
    if (color) x.style.color = color;
    if (bow) x.className = 'rainbow';
    out.push(x);
  };
  for (const m of (text || '').matchAll(MARK)) {
    const [all, tag, value, square] = m, name = (tag || '').toLowerCase();
    if (square && square.length > 1 && !DYES[square.toLowerCase()] || /^[a-z]$/.test(name)) continue; // only a word in brackets, or mana
    put(text.slice(at, m.index));
    at = m.index + all.length;
    if (name === 'color') color = DYES[(value || '').toLowerCase()] || (/^#[0-9a-f]{6}$/i.test(value) ? value : '');
    else if (name === 'rainbow') bow = true;
    else if (name === 'endcolor') color = '';
    else if (name === 'endrainbow') bow = false;
    else if (name === '/' || name === 'reset' || square === '') { color = ''; slant = bold = bow = false; }
    else if (square === '/' || square === 'i') slant = !slant;
    else if (square === '*') bold = !bold;
    else if (square) color = DYES[square.toLowerCase()];
    // Whatever else Forge has, such as {SHAKE}, moves the letters and is left out.
  }
  put((text || '').slice(at));
  return out;
}

/** Puts a conversation into its box, or hides the box. */
export function talk(box, t, answer) {
  box.hidden = !t;
  if (!t) return;
  box.replaceChildren(...(t.who ? [h('h2', null, t.who)] : []), h('p', null, ...rich(t.text)),
    h('div.buttons', null, ...t.options.map((o, i) => h('button' + (i ? '' : '.main'), { type: 'button', disabled: !!o.off, onclick: () => answer(o.n) }, ...(o.text ? rich(o.text) : ['Continue'])))));
  box.scrollTop = 0;
  box.querySelector('button:not(:disabled)')?.focus({ preventScroll: true });
}

const amount = d => d.of ? ` (${d.count || 0} of ${d.of})` : '';
const todo = d => (d.text || d.name) + amount(d);
// Forge's names of steps are short, and some are only a word, such as Travel.
const BARE = { Travel: 'Go to', Clear: 'Clear out', Leave: 'Leave town' };
const brief = d => (BARE[d.name] ? d.name === 'Leave' ? BARE.Leave : d.place ? `${BARE[d.name]} ${d.place}` : d.text || d.name : d.name || d.text) + amount(d);

/** The line with the quest that is followed, which leads to the log. */
export function tracker(onclick) {
  const line = h('button.tracker', { type: 'button', hidden: true, onclick });
  line.show = quests => {
    const q = quests?.find(q => q.track);
    line.hidden = !q;
    if (q) line.replaceChildren(h('b', null, q.name), h('span', null, ...rich(q.do.map(brief).join(' · '))));
  };
  return line;
}

export async function questLog({ screen }, back, toEvent) {
  let contest;
  const act = async body => { const r = await api('adventure/quests', body); contest = r.save.contest; draw(r.out); };
  const show = q => h('article.thing' + (q.track ? '.worn' : ''), null,
    h('header', null, h('h3', null, q.name), h('small', null, [q.story ? 'Story' : q.from && `From ${q.from}`, q.track && 'followed'].filter(Boolean).join(' · '))),
    q.text && h('p', null, ...rich(q.text)),
    q.do.length > 0 && h('ul', null, ...q.do.map(d => h('li', null, ...rich(todo(d)), d.place && !todo(d).includes(d.place) ? h('span.muted', null, ` at ${d.place}`) : ''))),
    q.pays && h('p.muted', null, ...rich(`Reward: ${q.pays}`)),
    h('div.buttons', null, !q.track && btn('Follow', () => act({ do: 'track', n: q.n }), '.main'),
      !q.story && btn('Abandon', () => confirm(`Abandon ${q.name}? The place that gave it to you will think less of you.`) && act({ do: 'abandon', n: q.n }), '.quiet')));
  function draw(quests) {
    screen(h('div.sheet.wide', null, h('header.bar', null, h('h1', null, 'Quests'), keyed(btn('Back', back, '.quiet'), 'escape')),
      contest && h('section', null, h('p', null, `You have entered a ${contest.kind === 'sealed' ? 'sealed tournament' : 'draft'}${contest.inn ? ` in ${contest.inn}` : ''}.`), h('div.buttons', null, btn('Go to your event', toEvent, '.main'))),
      quests.length ? h('p.muted', null, 'The one that you follow has an arrow on the map, if it is known where to go.') : h('p', null, 'Nothing to do right now. Look for a board with a “!” in towns.'),
      h('div.things', null, ...quests.map(show))));
  }
  await act({ do: 'look' });
}
