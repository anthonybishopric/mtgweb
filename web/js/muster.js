// Attacking and blocking: creatures that are tapped gather in a group, which then
// goes at what is tapped. This only keeps the books; the table shows them.
const same = (a, b) => a.k === b.k && a.i === b.i;

export class Muster {
  /** front tells which opponent is in front, whom creatures attack that were sent at nobody. */
  constructor(front) { this.front = front; this.begin(null); }

  /** Starts anew with a question for attackers or blockers, or with none. */
  begin(d) {
    this.d = d;
    this.group = [];      // those that wait for what they attack or block
    this.aims = new Map(); // attacker -> whom or what it was sent at
    this.pairs = [];      // [blocker, attacker]
  }

  option(id) { return this.d?.options.find(o => o.ref?.i === id); }
  /** Everything that any of these creatures can attack. */
  targets(ids = this.d.options.map(o => o.ref.i)) {
    return ids.flatMap(id => this.option(id).at || []).filter((r, i, l) => l.findIndex(x => same(x, r)) === i);
  }
  /** Whether there is a choice of what to attack. */
  get wide() { return this.d?.kind === 'attack' && this.targets().length > 1; }
  goes(o) { return o.n === 1 || this.group.includes(o.ref.i) || this.aims.has(o.ref.i); }
  /** What an attacker attacks: what it was sent at, or else the opponent in front. */
  aimOf(o) { return this.aims.get(o.ref.i) || o.at.find(r => r.k === 'p' && r.i === this.front()) || o.at[0]; }
  /** The attackers that a creature can still be told to block. */
  foesOf(id) { return this.option(id).can.filter(a => !this.pairs.some(p => p[0] === id && p[1] === a)); }

  /** Takes a creature into the group or out of it. What it was told before is forgotten when it goes out. */
  tap(id) {
    const o = this.option(id), blocks = this.pairs.filter(p => p[0] === id).length;
    if (this.group.includes(id)) this.group = this.group.filter(x => x !== id);
    else if (!o.can || blocks < Math.min(o.n || 1, o.can.length)) { this.group = [...this.group, id]; this.aims.delete(id); return; }
    this.pairs = this.pairs.filter(p => p[0] !== id);
  }
  /** Those that can still be added, which Select all does. */
  rest() { return this.d.options.filter(o => !this.group.includes(o.ref.i) && !this.aims.has(o.ref.i)); }
  all() { this.group = [...this.group, ...this.rest().map(o => o.ref.i)]; }

  /** Has those of the group go who can. Those who stay are in the group afterwards. */
  #part(can) {
    const go = this.group.filter(can);
    this.group = this.group.filter(id => !go.includes(id));
    return go;
  }
  /** Sends the group at a player, planeswalker or battle. It reports whether that is something to attack. */
  send(ref) {
    if (!this.group.length || !this.wide || !this.targets().some(r => same(r, ref))) return false;
    const to = id => this.option(id).at.find(r => same(r, ref));
    this.#part(to).forEach(id => this.aims.set(id, to(id)));
    return true;
  }
  /** Has the group block an attacker. */
  block(atk) { this.pairs = [...this.pairs, ...this.#part(id => this.foesOf(id).includes(atk)).map(id => [id, atk])]; }

  /** The attackers that are blocked by fewer creatures than they have to be, and by how many they have to. */
  short() { return (this.d.need || []).filter(([a, n]) => { const k = this.pairs.filter(p => p[1] === a).length; return k && k < n; }); }

  answer() {
    if (this.d.kind === 'block') return { pairs: this.pairs };
    const going = this.d.options.filter(o => this.goes(o));
    return { picks: going.map(o => this.d.options.indexOf(o)), ...(this.wide && going.length ? { at: going.map(o => this.aimOf(o)) } : {}) };
  }
}
