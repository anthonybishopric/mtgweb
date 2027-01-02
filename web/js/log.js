// The log of a duel: what happened, in words.
import { face, defOf } from './cards.js';

const LIBRARY = 1, HAND = 2, FIELD = 3, GRAVE = 4, EXILE = 5, STACK = 6;
const PLACE = { [LIBRARY]: 'library', [HAND]: 'hand', [GRAVE]: 'graveyard', [EXILE]: 'exile', [FIELD]: 'the battlefield' };

const list = l => l.length < 2 ? l.join('') : l.slice(0, -1).join(', ') + ' and ' + l.at(-1);
const cards = n => n === 1 ? 'a card' : `${n} cards`;

/** What something is called, and whose it is: always, or only if there are others like it. */
export function named(r, v, always) {
  if (r.k === 'p') return always && r.i === v.you && !v.watch ? 'you' : v.state.players[r.i].name;
  if (r.k === 's') return v.state.stack?.find(i => i.id === r.i)?.text || 'a spell';
  const c = v.state.cards[r.i], n = face(defOf(c))?.name;
  if (!n) return 'a card';
  const twin = always || c.tok || v.state.field.some(i => i !== r.i && defOf(v.state.cards[i]) === defOf(c)), p = c.zone === FIELD ? c.ctl : c.own;
  return !twin ? n : always && p === v.you && !v.watch ? `your ${n}` : `${v.state.players[p].name}’s ${n}`;
}

/** The lines for some events that came with a view: [{ text, turn }]. */
export function lines(events, v) {
  const out = [];
  const who = p => v.state.players[p]?.name;
  const same = (a, b) => a.c?.i === b.c?.i;
  // A shuffle deals the cards of a library out anew, so what went back into one is
  // no longer known by its number.
  const lost = e => events.some(x => x.m === 'ChangesZone' && x.to === LIBRARY && x.seq >= e.seq && same(x, e));
  const name = r => {
    if (!r) return '';
    if (r.k === 'p') return who(r.i);
    if (r.k === 's') return v.state.stack?.find(i => i.id === r.i)?.text || 'a spell';
    return face(defOf(v.state.cards[r.i]))?.name || 'a card';
  };
  /** Cards that moved together: by name, unless they went from one hidden place to another. */
  const these = l => {
    const hidden = z => z === LIBRARY || z === HAND;
    const names = l.map(e => hidden(e.from) && hidden(e.to) && e.p !== v.you || lost(e) ? 'a card' : name(e.c));
    const unknown = names.filter(n => n === 'a card').length;
    return list([...names.filter(n => n !== 'a card'), ...(unknown ? [unknown === names.length ? cards(unknown) : unknown === 1 ? 'another card' : `${unknown} other cards`] : [])]);
  };
  const at = l => l?.length ? list([...new Set(l.map(r => named(r, v)))]) : '';
  const on = l => l?.length ? ' on ' + at(l) : '';
  const followed = (e, m) => events.some(x => x.m === m && x.seq > e.seq && x.seq <= e.seq + 3 && same(x, e));

  /** What to say of cards that moved, or nothing if another event says it. */
  function moved(l) {
    const { from, to, p, text } = l[0], w = who(p);
    if (from === LIBRARY && to === LIBRARY) return null; // a scry
    if (text === 'mill') return `${w} mills ${these(l)}`;
    const go = l.length > 1 ? 'go' : 'goes';
    if (from === FIELD && to === GRAVE) return `${these(l)} ${go} to the graveyard`;
    if (from === STACK || to === STACK) return null; // casting, and what becomes of a spell
    if (![from, to].some(z => z === LIBRARY || z === GRAVE) || !PLACE[from] || !PLACE[to]) return null;
    const owned = z => z === LIBRARY || z === HAND || z === GRAVE; // the battlefield and exile are everybody's
    const start = owned(from) ? `${w}’s ${PLACE[from]}` : PLACE[from];
    const end = owned(to) && !owned(from) ? `${w}’s ${PLACE[to]}` : to === LIBRARY || to === GRAVE ? 'the ' + PLACE[to] : PLACE[to];
    return `${these(l)} ${go} from ${start} to ${end}`;
  }
  const said = e => e.from === LIBRARY && e.to === HAND && followed(e, 'Drawn') || e.text === 'discard' || e.to === FIELD && followed(e, 'LandPlayed')
    || e.from === FIELD && e.to === GRAVE && followed(e, 'Sacrificed');

  /** Whom a title was taken from, if anybody else had it. */
  const from = (e, what) => e.aims?.length && e.aims[0].i !== e.p ? `${what && `, taking ${what}`} from ${who(e.aims[0].i)}` : '';

  const SAY = {
    Turn: e => `Turn ${e.n}: ${who(e.p)}`,
    SpellCast: e => `${who(e.p)} casts ${name(e.c)}${{ [GRAVE]: ' from the graveyard', [EXILE]: ' from exile', [LIBRARY]: ' from the library' }[e.from] || ''}${on(e.aims)}`,
    LandPlayed: e => `${who(e.p)} plays ${name(e.c)}`,
    Ability: e => `${who(e.p)} uses ${name(e.c)}${e.text?.[0] === '[' ? ` (${e.text.slice(1).split(']')[0]})` : ''}${on(e.cs)}`, Trigger: e => e.text + on(e.aims), Attacks: e => `${name(e.c)} attacks${v.state.players.length > 2 && e.tg ? ' ' + name(e.tg) : ''}`, Blocks: e => `${name(e.c)} blocks ${name(e.tg)}`,
    DamageDone: e => `${name(e.src)} deals ${e.n} to ${name(e.tg)}`, LifeGained: e => `${who(e.p)} gains ${e.n} life`,
    Sacrificed: e => `${who(e.p)} sacrifices ${name(e.c)}`, Countered: e => `${e.text} is countered`, Fizzle: e => `${e.text} has no legal target`, GameOver: e => e.text, Left: e => e.text,
    Regenerated: e => `${name(e.c)} regenerates`, Reveal: e => `${who(e.p)} shows ${list((e.defs || []).map(d => face(d)?.name))}`,
    RoomEntered: e => `${who(e.p)} enters ${e.text}`, DungeonCompleted: e => `${who(e.p)} completes a dungeon`,
    BecomeMonarch: e => `${who(e.p)} becomes the monarch` + from(e, 'the crown'),
    TakesInitiative: e => `${who(e.p)} takes the initiative` + from(e, ''),
    Named: e => `${who(e.p)} names ${e.text} for ${name(e.c)}`,
    Shuffled: e => `${who(e.p)} shuffles`,
    Day: e => (e.text === 'night' ? 'It becomes night' : 'It becomes day') + why(e),
  };
  /** Why it became day or night, if that was for the spells of the turn before and not for a card. */
  function why(e) {
    const turn = events.findLast(x => x.m === 'Turn' && x.seq < e.seq);
    if (!turn || events.some(x => x.seq > turn.seq && x.seq < e.seq && ['SpellCast', 'Ability', 'Trigger', 'LandPlayed'].includes(x.m))) return '';
    return e.text === 'night' ? ': last turn’s player cast no spells' : ': last turn’s player cast two or more spells';
  }
  // These are told together when several follow one another.
  const GROUP = {
    ChangesZone: moved,
    Drawn: l => `${who(l[0].p)} draws ${these(l.map(e => ({ ...e, from: LIBRARY, to: HAND })))}`,
    Discarded: l => `${who(l[0].p)} discards ${these(l.map(e => ({ ...e, from: HAND, to: GRAVE })))}`,
  };

  let run = [];
  const tell = () => {
    const text = run.length && GROUP[run[0].m](run);
    if (text) out.push({ text });
    run = [];
  };
  const alike = (a, b) => ['m', 'p', 'from', 'to', 'text'].every(k => a[k] === b[k]);
  for (const e of events) {
    if (e.m === 'ChangesZone' && said(e)) continue;
    if (GROUP[e.m]) {
      if (run.length && !alike(run[0], e)) tell();
      run.push(e);
      continue;
    }
    if (e.m === 'Scry' || e.m === 'Surveil') { // the cards it put away came just before
      const away = run[0]?.m === 'ChangesZone' && run[0].p === e.p && run[0].from === LIBRARY && run[0].to === (e.m === 'Scry' ? LIBRARY : GRAVE) && !run[0].text ? run : [];
      if (away.length) run = [];
      tell();
      out.push({ text: `${who(e.p)} ${e.m === 'Scry' ? 'scries' : 'surveils'} ${e.n}` + (!away.length ? '' : e.m === 'Scry' ? `, putting ${away.length} on the bottom` : `, putting ${these(away)} into the graveyard`) });
      continue;
    }
    const text = SAY[e.m]?.(e);
    if (!text) continue;
    tell();
    out.push({ text, turn: e.m === 'Turn' });
  }
  tell();
  return out;
}
