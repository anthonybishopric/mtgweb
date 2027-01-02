// Going to and fro in the replay of a game: the controls, and which move comes next.
import { h, api, toast } from './util.js';

/**
 * send asks the server for the game as it was after some moves. beat says how long something takes
 * that usually takes so many milliseconds, prompt and buttons are where the controls go, and options
 * where one chooses what to see. over reports whether the page was left.
 */
export function reel(gameId, { send, beat, over, prompt, buttons, options }) {
  let at = 0, next = null, moves = [], seat = null, open = false, playing = false, busy = false, stray = false, can, kept;
  let box, slide, play, last = null; // what is shown, and the last view

  /** Asks for the game as it was after some moves. The page shows it when it comes. */
  function goTo(n, anyway) {
    n = Math.max(0, Math.min(n, moves.length));
    if (busy && !anyway) { next = n; return; } // only the last wish counts
    busy = true;
    next = null;
    if (!send({ t: 'go', seat, seq: n, on: open })) busy = false;
  }
  const stop = () => { playing = false; };
  const steps = () => moves.length;
  /** The number of moves at which something can be seen to have happened next, or before. */
  const nextStep = () => { let n = at + 1; while (n < steps() && moves[n - 1].q) n++; return Math.min(n, steps()); };
  const lastStep = () => { let n = at - 1; while (n > 0 && moves[n - 1].q) n--; return Math.max(n, 0); };
  const turns = () => moves.flatMap((m, i) => m.t ? [i + 1] : []);
  const nextTurn = () => turns().find(n => n > at) ?? steps();
  const lastTurn = () => turns().findLast(n => n < at - 1) ?? 0; // from the middle of a turn, to its beginning
  const step = to => { stop(); goTo(to()); };

  function playOn() {
    playing = !playing;
    if (playing) goTo(at >= steps() ? 0 : nextStep());
    controls();
  }

  function build(l) {
    const b = (sign, name, f, cls = '') => h('button' + cls, { type: 'button', title: name, ariaLabel: name, onclick: f }, sign);
    box = h('div.reel', null,
      slide = h('input', { type: 'range', min: 0, ariaLabel: 'Move', oninput: () => { stop(); goTo(+slide.value); } }),
      h('div.buttons', null, b('«', 'Back a turn', () => step(lastTurn)), b('‹', 'Back a move', () => step(lastStep)), play = b('', '', playOn, '.main'), b('›', 'Next move', () => step(nextStep)), b('»', 'Next turn', () => step(nextTurn))));
    options.replaceChildren(...(can ? [
      h('label', null, 'Seen by ', h('select', { onchange: e => { seat = +e.target.value; goTo(at); } }, ...l.map((p, i) => h('option', { value: i, selected: i === seat }, p.name)))),
      h('label', null, h('input', { type: 'checkbox', checked: open, onchange: e => { open = e.target.checked; goTo(at); } }), 'All hands open'),
    ] : [h('p.muted', null, 'You see your own side until the tournament is over.')]),
    h('label', { title: 'Other replays are deleted after 90 days' }, h('input', { type: 'checkbox', checked: !!kept, onchange: async e => {
      const t = e.target;
      try { await api(`replays/${gameId}/keep`, { on: t.checked }); toast(t.checked ? 'This replay is kept for good' : 'This replay is deleted 90 days after the game'); } catch (x) { t.checked = !t.checked; toast(x.message); }
    } }), 'Keep this replay'));
  }

  function controls() {
    if (!last) return;
    const s = last.state, l = s.players;
    prompt.replaceChildren(s.over ? (s.winner < 0 ? 'The game ends in a draw' : `${l[s.winner].name} wins`) : s.setup ? 'Opening hands' : `Turn ${s.turn}: ${l[s.active].name}`,
      ...(stray ? [h('small.reason', null, 'Cards have been corrected since, so this part may differ from what happened.')] : []));
    if (!box) build(l);
    slide.max = steps();
    if (document.activeElement !== slide || next == null) slide.value = at;
    play.textContent = playing ? 'Pause' : 'Play';
    play.title = play.ariaLabel = playing ? 'Pause' : 'Play';
    if (box.parentElement !== buttons) buttons.replaceChildren(box);
  }

  return {
    /** Is told the moves of the game, when the connection is made. */
    load(m) {
      moves = m.moves || [];
      seat ??= m.seat;
      can = m.open;
      kept = m.kept;
      busy = false;
      goTo(at, true);
    },
    /** Shows the controls for a view. */
    show(v) { last = v; controls(); },
    /** What follows once a view has been drawn. */
    async drawn(v) {
      last = v;
      at = v.at;
      busy = false;
      stray = v.stray;
      controls();
      if (next != null) { goTo(next); return; }
      if (!playing) return;
      if (at >= steps()) { stop(); controls(); return; }
      await new Promise(f => setTimeout(f, beat(700)));
      if (playing && !busy && !over()) goTo(nextStep());
    },
    /** The arrow keys, which go a whole turn with shift. */
    key(e) { step(e.key === 'ArrowLeft' ? (e.shiftKey ? lastTurn : lastStep) : e.shiftKey ? nextTurn : nextStep); },
  };
}
