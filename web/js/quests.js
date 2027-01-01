// Quests: what they have to say, the line about the one that is followed, and the log of them.
import { h, api, btn } from './util.js';

/** Puts a conversation into its box, or hides the box. */
export function talk(box, t, answer) {
  box.hidden = !t;
  if (!t) return;
  box.replaceChildren(...(t.who ? [h('h2', null, t.who)] : []), h('p', null, t.text),
    h('div.buttons', null, ...t.options.map((o, i) => h('button' + (i ? '' : '.main'), { type: 'button', disabled: !!o.off, onclick: () => answer(o.n) }, o.text || 'Continue'))));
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
    if (q) line.replaceChildren(h('b', null, q.name), h('span', null, q.do.map(brief).join(' · ')));
  };
  return line;
}

export async function questLog({ screen }, back) {
  const act = async body => draw((await api('adventure/quests', body)).out);
  const show = q => h('article.thing' + (q.track ? '.worn' : ''), null,
    h('header', null, h('h3', null, q.name), h('small', null, [q.story ? 'Story' : q.from && `From ${q.from}`, q.track && 'followed'].filter(Boolean).join(' · '))),
    q.text && h('p', null, q.text),
    q.do.length > 0 && h('ul', null, ...q.do.map(d => h('li', null, todo(d), d.place && !todo(d).includes(d.place) ? h('span.muted', null, ` at ${d.place}`) : ''))),
    q.pays && h('p.muted', null, `Reward: ${q.pays}`),
    h('div.buttons', null, !q.track && btn('Follow', () => act({ do: 'track', n: q.n }), '.main'),
      !q.story && btn('Abandon', () => confirm(`Abandon ${q.name}? The place that gave it to you will think less of you.`) && act({ do: 'abandon', n: q.n }), '.quiet')));
  function draw(quests) {
    screen(h('div.sheet.wide', null, h('header.bar', null, h('h1', null, 'Quests'), btn('Back', back, '.quiet')),
      quests.length ? h('p.muted', null, 'The one that you follow has an arrow on the map, if it is known where to go.') : h('p', null, 'Nothing to do right now. Look for a board with a “!” in towns.'),
      h('div.things', null, ...quests.map(show))));
  }
  await act({ do: 'look' });
}
