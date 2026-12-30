// A draft with other people, and the tournament after it. The server says how
// things stand whenever that changes.
import { h, api, btn, toast } from './util.js';
import { fetchFaces, pip } from './cards.js';
import { limited } from './limited.js';
import { playFriend } from './friend.js';
import { go, leave } from './router.js';
import { avatar, dress } from './avatar.js';
import { quitPod } from './quit.js';

const list = l => l.length < 2 ? l.join('') : l.slice(0, -1).join(', ') + ' and ' + l.at(-1);
const minutes = ms => { const n = Math.ceil(ms / 60000); return `${n} minute${n === 1 ? '' : 's'}`; };

export async function pod(page, id) {
  const { screen, current, onLeave, title } = page;
  const say = async body => show(await api('pod/' + id, body));
  // The connection outlives what is drawn, but not the page.
  let ours = false;
  const draw = (...kids) => {
    if (!current()) return;
    if (ours) onLeave(null);
    ours = true;
    screen(...kids);
    onLeave(stop);
  };
  const drafts = limited({ ...page, screen: draw });
  let now = null, have = '', ends = null, waits = null, over = false, ws = null, again = null, retry = 500, playing = '', wanted = false;

  // ---- drafting

  const clock = h('b'), who = h('span', { role: 'status' });
  const status = h('span.table-status', null, clock, who);
  const idle = h('div'); // the others, while there is nothing to pick from
  const beat = () => {
    if (ends != null) {
      const s = Math.max(0, Math.ceil((ends - performance.now()) / 1000));
      clock.textContent = ` · ${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
      clock.classList.toggle('dear', s <= 10);
    }
    if (waits != null && now?.stage === 'play') patience();
  };
  const tick = setInterval(beat, 250);

  async function draft(v) {
    ends = v.left == null ? null : performance.now() + v.left;
    if (ends == null) clock.textContent = ''; else beat();
    const slow = v.seats.filter((x, i) => x.busy && i !== v.you).map(x => x.name + (x.here ? '' : ' (away)'));
    who.textContent = v.took && slow.length ? ` · Waiting for ${list(slow)}` : '';
    const more = (v.seats[v.you].packs || 1) - 1;
    if (more) who.textContent = ` · ${more} more pack${more > 1 ? 's' : ''} waiting for you`;
    if (v.long && !v.draft.pack) idle.replaceChildren(others(v));
    const at = `${v.draft.pool.length} ${v.draft.pack?.length || 0}`;
    if (at === have) return; // the same pack, which stays as it is
    have = at;
    await fetchFaces([...(v.draft.pack || []), ...v.draft.pool].map(p => p.n));
    if (!current() || have !== at) return; // there is a later one already
    if (!v.draft.pack) {
      drafts.idle(v.draft, { list: idle, lost, leave: () => leave('/'), quit });
      return;
    }
    drafts.draft(v.draft, {
      took: v.took, status,
      take: (take, n) => say({ take, have: n }),
      leave: () => leave('/'),
    });
  }

  // ---- the tournament

  const name = (v, i) => v.seats[i].name + (i === v.you ? ' (you)' : '');
  const face = (v, i) => { const a = avatar(); dress(a, v.seats[i].avatar || '', v.seats[i].name); return a; };
  /** Everybody else at the table, in the order that they sit in, and what they do while there is no pack for this player. */
  const others = v => h('table.standings', null, h('thead', null, h('tr', null, h('th', null, 'Player'), h('th', null, 'Status'))),
    h('tbody', null, ...v.seats.slice(1).map((_, k) => {
      const i = (v.you + k + 1) % v.seats.length, x = v.seats[i];
      return h('tr', null, h('td', null, h('span.one', null, face(v, i), h('span', null, x.name, h('small', null, !x.person ? ' computer' : x.here ? ' here' : ' away')))),
        h('td', null, x.packs ? h('b', null, `Picking from ${x.packs} pack${x.packs > 1 ? 's' : ''}`) : h('span.muted', null, 'Waiting for a pack')));
    })));
  const lead = x => (x.leads || []).map(l => l.name).join(' and ');
  const alone = h('div.buttons');

  function patience() {
    const left = waits - performance.now(), m = mine(now);
    const foe = now.seats[m.seats.find(s => s !== now.you)].name;
    if (left > 0) { if (alone.dataset.at !== minutes(left)) { alone.dataset.at = minutes(left); alone.replaceChildren(h('span.muted', null, `If ${foe} does not come, you can start without them in ${minutes(left)}.`)); } } else if (alone.dataset.at !== 'now') {
      alone.dataset.at = 'now';
      alone.replaceChildren(btn(`Start without ${foe}`, () => { wanted = true; return say({ ready: true, alone: true }); }));
    }
  }

  // A connection can die without a word, and those still to finish may be gone for good.
  // The server knows both, and is asked now and then.
  const gist = v => JSON.stringify({ ...v, left: 0, wait: 0, stuck: v?.stuck == null ? 0 : Math.ceil(v.stuck / 60000) });
  const poll = setInterval(async () => {
    if (document.hidden || over || !now) return;
    const had = gist(now), v = await api('pod/' + id, {}).catch(() => null);
    if (!v || over || gist(v) === had) return;
    setTimeout(() => { // unless the connection was about to say so
      if (over || gist(now) !== had) return;
      const s = ws;
      connect();
      s?.close();
      show(v).catch(e => toast(e.message));
    }, 500);
  }, 8000);
  function goOn(v) {
    if (v.stuck == null || v.stuck > 9 * 60000) return null; // they were here a moment ago
    if (v.stuck > 0) return h('p.muted', null, `Nobody left to play has been here for a while. You can go on without them in ${minutes(v.stuck)}.`);
    return h('div.buttons', null, btn('Go on without them', () => {
      if (confirm('Go on? Those who have not finished this round lose their matches in it.')) return say({ goOn: true });
    }));
  }

  const mine = v => v.rounds.at(-1).find(m => m.seats.includes(v.you));

  /** What there is to do now. */
  function next(v) {
    const m = mine(v), me = m.seats.indexOf(v.you), foe = v.seats[m.seats[1 - me]], n = v.rounds.length;
    if (v.stage === 'over') {
      const first = v.standings[0];
      return h('section.next', null, h('h2', null, first.seat === v.you ? 'You won the draft!' : `${v.seats[first.seat].name} won the draft`), h('p', null, `Everybody has played ${v.of} rounds. You came ${['first', 'second', 'third', 'fourth', 'fifth', 'sixth', 'seventh', 'eighth'][v.standings.findIndex(s => s.seat === v.you)]}.`));
    }
    const heading = h('h2', null, `Round ${n} of ${v.of}: you play ${foe.name}`);
    const score = m.need > 1 && m.wins[0] + m.wins[1] > 0 && h('p', null, `Games: ${m.wins[me]} to ${m.wins[1 - me]}.`);
    if (v.seats[v.you].busy) return h('section.next', null, heading, h('p', null, 'First finish your deck. The computer has made one from your cards to begin with.'), h('div.buttons', null, btn('Build your deck', () => go('/event/' + v.event), '.main')));
    if (m.over) {
      const left = v.rounds.at(-1).filter(x => !x.over).map(x => `${v.seats[x.seats[0]].name} against ${v.seats[x.seats[1]].name}`);
      return h('section.next', null, h('h2', null, `Round ${n} of ${v.of}: you ${m.wins[me] > m.wins[1 - me] ? 'beat' : 'lost to'} ${foe.name}${m.need > 1 ? `, ${m.wins[me]} to ${m.wins[1 - me]}` : ''}`), h('p', { role: 'status' }, left.length ? `Still playing: ${list(left)}.` : ''), goOn(v));
    }
    const ready = m.ready[me];
    const now = v.long && foe.person && !foe.busy; // it starts without them, since they can play later
    const word = m.game ? now ? 'Go to the game' : 'Return to the game' : m.wins[0] + m.wins[1] + (m.drawn || 0) ? 'Next game' : 'Play';
    const play = btn(foe.person && !m.game && !now ? ready ? 'Not ready after all' : 'I’m ready' : word, async () => {
      if (m.game) { await enter(m.game); return; }
      wanted = now || !ready;
      await say({ ready: wanted });
    }, ready && !m.game && !now ? '' : '.main');
    const about = !foe.person || m.game ? '' : now ? `You need not be here at the same time as ${foe.name}. The game waits for whoever is to move.` : ready ? `Waiting for ${foe.name}, who is ${foe.busy ? 'still building a deck' : foe.here ? 'here but not ready' : 'not here'}.` : m.ready[1 - me] ? `${foe.name} is ready.` : `The game starts when you are both ready. ${foe.name} is ${foe.busy ? 'still building a deck' : foe.here ? 'here' : 'not here now'}.`;
    return h('section.next', null, heading, score, h('p', { role: 'status' }, about), h('div.buttons', null, play), alone);
  }

  const enter = game => go('/game/' + game, { back: '/pod/' + id });

  function round(v, l, i) {
    return h('section', null, h('h3', null, `Round ${i + 1}`), h('ol.pairs', null, ...l.map(m => {
      const won = m.over && (m.wins[0] > m.wins[1] ? 0 : 1);
      const one = k => h('span.one' + (won === k ? '.won' : m.over ? '.lost' : ''), null, face(v, m.seats[k]), h('span', null, name(v, m.seats[k])));
      return h('li' + (m.seats.includes(v.you) ? '.mine' : ''), null, one(0), h('b', { title: m.over ? 'Final' : m.live ? 'Playing now' : 'Not playing yet' }, m.over || m.wins[0] + m.wins[1] ? `${m.wins[0]}–${m.wins[1]}` : m.live ? 'playing' : 'vs'), one(1));
    })));
  }

  function tournament(v) {
    waits = v.wait == null ? null : performance.now() + v.wait;
    alone.replaceChildren();
    delete alone.dataset.at;
    const m = mine(v);
    if (v.stage === 'play' && m.game && m.game !== playing && wanted) { // it begins
      playing = m.game;
      wanted = false;
      enter(m.game).catch(e => toast(e.message));
      return;
    }
    const table = h('table.standings', null, h('thead', null, h('tr', null, h('th'), h('th', null, 'Player'), h('th', null, 'Matches'), h('th', null, 'Games'))),
      h('tbody', null, ...v.standings.map((s, i) => {
        const x = v.seats[s.seat];
        return h('tr' + (s.seat === v.you ? '.mine' : ''), null, h('td', null, String(i + 1)),
          h('td', null, h('span.one', null, face(v, s.seat), h('span', null, name(v, s.seat), ' ', ...[...(x.colors || '')].filter(c => 'WUBRG'.includes(c)).map(pip), !x.person && h('small', null, ' computer'), x.person && s.seat !== v.you && v.stage === 'play' && h('small', null, x.here ? ' here' : ' away'), lead(x) && h('small', null, ' with ' + lead(x))))),
          h('td', null, `${s.won}–${s.lost}`), h('td', null, `${s.games[0]}–${s.games[1]}`));
      })));
    const at = scrollY;
    draw(h('div.sheet.mid.pod', null, h('header.bar', null, h('h1', null, v.sets.join(', ')), btn('Back', () => leave('/'), '.quiet')), lost,
      next(v),
      h('div.buttons', null,
        !v.seats[v.you].busy && v.stage === 'play' && !m.game && btn('Change your deck', () => go(`/event/${v.event}/deck`)),
        !v.seats[v.you].busy && btn('See your deck', () => go('/deck/' + v.event)),
        v.stage === 'over' && btn('Play friends with it', () => playFriend(v.kind === 'commander' ? 'cube' : 'regular', 'event:' + v.event))),
      h('h2', null, 'Standings'), table,
      h('p.muted', null, 'Three rounds. Each time you meet somebody who has done about as well as you. With equal wins, those with stronger opponents come first.'),
      h('div.rounds', null, ...v.rounds.map((l, i) => round(v, l, i)).toReversed()),
      v.stage === 'play' && h('div.buttons', null, btn('Leave or cancel the tournament', quit, '.quiet'))));
    scrollTo(0, at);
  }

  async function quit() {
    if (await quitPod(id, now.seats.filter((x, i) => x.person && i !== now.you).map(x => x.name), now.stage)) { stop(); await leave('/'); }
  }

  // ---- what the server says

  let turn = Promise.resolve();
  function show(v) {
    if (over || !current()) return turn;
    if (v.t !== 'pod') {
      stop();
      return go('/', { replace: true }).then(() => toast(v.by ? `${v.by} canceled this draft` : 'You have no seat in that draft'));
    }
    const was = now;
    now = v;
    title(v.sets.join(', '));
    return turn = turn.catch(() => {}).then(async () => {
      if (now !== v || !current()) return; // there is news already
      if (v.stage === 'draft') { await draft(v); return; }
      ends = null;
      if (was?.stage === 'draft') { stop(); await go('/event/' + v.event); return; }
      tournament(v);
    });
  }

  const lost = h('p.dear', { role: 'status', hidden: true }, 'Reconnecting…');
  function connect() {
    clearTimeout(again);
    const s = ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/pod/${id}`);
    s.onmessage = e => { if (s !== ws) return; retry = 500; lost.hidden = true; show(JSON.parse(e.data)).catch(x => { console.error(x); toast(x.message); }); };
    s.onclose = () => { if (s === ws && !over) { lost.hidden = false; again = setTimeout(connect, retry); retry = Math.min(retry * 2, 8000); } };
  }
  const back = () => { if (!document.hidden && !over) { const s = ws; connect(); s?.close(); } };
  function stop() { over = true; clearInterval(tick); clearInterval(poll); clearTimeout(again); ws?.close(); document.removeEventListener('visibilitychange', back); }

  draw(h('p.loading', { role: 'status' }, 'Dealing the cards…'));
  await show(await api('pod/' + id, {}));
  if (over || !current()) { stop(); return; }
  document.addEventListener('visibilitychange', back);
  connect();
}
