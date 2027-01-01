// The overworld: a canvas that scrolls over the generated map. The browser moves
// the hero and the enemies; the server is told where the hero got to and decides
// which enemies exist, what a duel is against, and what it pays.
import { keyed } from './keys.js';
import { rich, talk, tracker } from './quests.js';
import { h, api, guard, toast, dialog, calm } from './util.js';

let sheets = null; // the pictures that cmd/sprites has put there, if any
const images = {};
export async function loadArt() {
  if (sheets) return sheets;
  sheets = {};
  try {
    const res = await fetch('/forge-art/atlas.json');
    if (res.ok) sheets = await res.json();
  } catch { /* the map is drawn with plain shapes instead */ }
  return sheets;
}
let tiles = null; // of the floors in dungeons and towns
export async function loadTiles() {
  if (tiles) return tiles;
  tiles = { at: () => null };
  try {
    const res = await fetch('/forge-art/tiles.json');
    if (!res.ok) return tiles;
    const { img, row, cells } = await res.json(), image = new Image();
    image.src = '/forge-art/' + img;
    await image.decode();
    const where = new Map(Object.entries(cells).flatMap(([name, [first, ...l]]) => l.map((n, i) => [name + n, first + i])));
    tiles = { image, at: (name, n) => { const i = where.get(name + n); return i === undefined ? null : [i % row * 16, Math.floor(i / row) * 16]; } };
  } catch { /* the floors are drawn with plain colors instead */ }
  return tiles;
}
export function image(sheet) {
  const s = sheets[sheet];
  if (!s) return null;
  const i = images[s.img] ||= Object.assign(new Image(), { src: '/forge-art/' + s.img });
  return i.complete && i.naturalWidth ? i : null;
}

const TOWNS = ['WasteTown', 'PlainsTown', 'IslandTown', 'SwampTown', 'MountainTown', 'ForestTown'];
const CAPITALS = ['WasteTown', 'PlainsCapital', 'IslandCapital', 'SwampCapital', 'MountainCapital', 'ForestCapital'];
const TREES = ['WasteTree', 'PlainsTree', 'IslandTree', 'SwampTree', 'MountainTree', 'WoodTree'];
// Tiles of Forge's main.png that lie well next to each other, for each land, and for roads.
const GROUND = [[2817], [5058], [3560], [2515], [1605], [2563, 2563, 2247, 2409]], PEBBLES = 1229;
const DIRS = ['Right', 'RightDown', 'Down', 'LeftDown', 'Left', 'LeftUp', 'Up', 'RightUp'];

// What stands in for a picture that is not here: something of the same sort. The names are Forge's.
const LIKE = [[/^(Cave|frostbittencavern|digsite)/, 'Cave'], [/^(Fort|Monastery|BarbarianCamp|SnowAbbey|Nahiri|Zedruu)/, 'Fort'], [/Tower|library/, 'MageTower'], [/Forge|Slobad|Phyrex|Furnace|GitLab|Dross/, 'Factory'],
  [/castle|hall_|Tibalt|Jace|Basilica/i, 'Castle'], [/Grove|Forest$|Garruk|jungle|Slimefoot/, 'EvilGrove'], [/Kiora|Grolnok/, 'MerfolkPool'], [/Aerie|Skep|Xira/, 'Nest'], [/Town|Capital|farm/, 'WasteTown']];

/** The picture of a place and where its frames are in it, or nothing. */
function building(p) {
  const own = p.look || (p.kind === 'castle' ? 'Castle' : (p.kind === 'capital' ? CAPITALS : TOWNS)[p.biome]);
  const names = [own, ...(LIKE.find(([r]) => r.test(own)) || []).slice(1), { dungeon: 'Cave', castle: 'Castle' }[p.kind] || 'WasteTown'];
  for (const n of names) for (const sheet of ['buildings', 'buildingsbosses']) { const fr = sheets[sheet]?.f[n]; if (fr) return [image(sheet), fr]; }
  return [];
}

/** Mixes tile coordinates into a repeatable number, so scenery needs no storage. */
export const mix = (x, y, s) => { let n = Math.imul(x * 73856093 ^ y * 19349663 ^ s * 83492791, 0x5bd1e995); n ^= n >>> 15; return (Math.imul(n, 0x27d4eb2d) >>> 0) / 4294967296; };

/** The name of the deck that somebody plays with. */
export const deckName = save => save.decks ? save.decks[save.pick || 0].name : 'First deck';

/** The button that leads to the decks, with the one in use. */
/** The button that makes the small map large, and small again. */
export const large = mini => keyed(h('button.larger', { type: 'button', title: 'Larger map', 'aria-label': 'Larger map', onclick: e => { e.currentTarget.classList.toggle('on', mini.classList.toggle('large')); e.currentTarget.blur(); } }, '⤢'), 'm');

export function deckButton(save, onclick) {
  const want = save.mode === 'Commander' ? 100 : 40, n = (save.deck?.length || 0) + (save.leads?.length || 0), short = n < want;
  return h('button.deckname' + (short ? '.short' : ''), { type: 'button', title: `Your decks. You play with ${deckName(save)}`, 'aria-label': `Decks. In use: ${deckName(save)}, ${n} cards`, onclick }, 'Deck', h('small', null, short ? `${deckName(save)} (${n} of ${want})` : deckName(save)));
}

let land = {}; // the map that was sent last, and the seed of its adventure

/** The adventure with its map, which is sent only once. */
export async function unfold() {
  const w = await api('adventure' + (land.map ? '?have=' + land.seed : ''));
  if (w.map) land = { seed: w.save.seed, map: w.map }; else w.map = land.map;
  return w;
}

export async function overworld(root, { world, onDuel, onDungeon, onDeck, onItems, onQuests, onWorldPage, onMenu }) {
  const [art] = await Promise.all([loadTiles(), loadArt()]);
  const T = world.tile, N = world.size;
  const tiles = Uint8Array.from(atob(world.map), c => c.charCodeAt(0));
  let save = world.save;
  const hero = { x: save.x, y: save.y, dir: 'Down', moving: false };
  let roam = new Map();
  let goal = null, busy = false, stopped = false, near = null;
  const held = new Set();
  let finger = null;

  const canvas = h('canvas.world', { tabIndex: 0, 'aria-label': 'World map. Move with the arrow keys or by clicking.' });
  const mini = h('canvas.mini', { width: N, height: N, 'aria-hidden': 'true' });
  const life = h('b'), gold = h('b'), wins = h('b'), shards = h('b');
  const knacks = h('div.knacks', null, ...(world.knacks || []).map((k, i) => h('button', { type: 'button', title: k.text, onclick: () => use(k) }, `${k.name} · ${k.shards} (${i + 1})`)));
  const magic = {}; // when what was used wears off
  const under = kind => (magic[kind] || 0) > performance.now();
  const speech = h('div.speech', { hidden: true, role: 'dialog', 'aria-label': 'Conversation' }), task = tracker(() => leave(onQuests));
  const enter = keyed(h('button.main.enter', { type: 'button', hidden: true, onclick: () => visit() }), 'enter');
  root.replaceChildren(h('div.over', null, canvas,
    h('header.hud', null, h('span.stat.lifestat', null, 'Life ', life), h('span.stat', null, 'Gold ', gold), h('span.stat', null, 'Shards ', shards), h('span.stat', null, 'Wins ', wins),
      keyed(deckButton(save, () => leave(onDeck)), 'e'), keyed(h('button', { type: 'button', onclick: () => leave(onItems) }, 'Items'), 'i'), keyed(h('button', { type: 'button', onclick: () => leave(onQuests) }, 'Quests'), 'q'), save.realm && h('button', { type: 'button', onclick: () => leave(onWorldPage) }, 'Players'), keyed(h('button', { type: 'button', onclick: () => leave(onMenu) }, 'Menu'), 'escape'), task),
    mini, large(mini), knacks, enter, speech));
  const c = canvas.getContext('2d');
  // A tile is the number of its land, with marks if the world is from Forge; see adventure/forge/world.go.
  const LAND = 7, ROAD = 8, SOLID = 16;
  const raw = (x, y) => x < 0 || y < 0 || x >= N || y >= N ? 0 : tiles[y * N + x];
  const at = (x, y) => raw(x, y) & LAND;
  const walk = (x, y) => { const t = raw(Math.floor(x / T), Math.floor(y / T)); return (t & (LAND | ROAD)) !== 0 && !(t & SOLID); };
  let shown = world.places.filter(p => !p.hidden), quests = [], wanted = new Set(), target = null;

  // The land never changes, so it is painted once in blocks as they come into view.
  const BLOCK = 16, blocks = new Map();
  function block(bx, by) {
    const k = by * 1000 + bx;
    let b = blocks.get(k);
    if (b && b.done) return b;
    if (!b && blocks.size > 150) blocks.delete(blocks.keys().next().value); // a world from Forge has 2000
    b = b || Object.assign(document.createElement('canvas'), { width: BLOCK * T, height: BLOCK * T });
    const g = b.getContext('2d');
    const terrain = image('terrain'), decor = image('decor');
    b.done = (!sheets.terrain || !!terrain) && (!sheets.decor || !!decor);
    for (let y = by * BLOCK; y < (by + 1) * BLOCK; y++) {
      for (let x = bx * BLOCK; x < (bx + 1) * BLOCK; x++) paint(g, terrain, decor, x, y, (x - bx * BLOCK) * T, (y - by * BLOCK) * T);
    }
    blocks.set(k, b);
    return b;
  }

  /** Draws one autotile: each quarter picks an edge, corner or middle by its neighbours. */
  function auto(g, img, f, same, px, py) {
    const [sx, sy] = f, q = T / 2;
    for (const [qx, qy] of [[0, 0], [1, 0], [0, 1], [1, 1]]) {
      const dx = qx ? 1 : -1, dy = qy ? 1 : -1;
      const hz = same(dx, 0), vt = same(0, dy);
      let cx, cy; // a cell of the 3 by 4 sheet
      if (hz && vt) { if (same(dx, dy)) { cx = 1; cy = 2; } else { cx = 2; cy = 0; } }
      else { cx = hz ? 1 : qx * 2; cy = vt ? 2 : 1 + qy * 2; }
      g.drawImage(img, sx + cx * T + qx * q, sy + cy * T + qy * q, q, q, px + qx * q, py + qy * q, q, q);
    }
  }

  function paint(g, terrain, decor, x, y, px, py) {
    const t = at(x, y);
    if (!terrain) {
      g.fillStyle = t ? '#' + world.biomes[t - 1].color : '#0054a2';
      g.fillRect(px, py, T, T);
      if (!t) return;
      const f = raw(x, y), l = GROUND[t - 1] || [];
      const tile = art.at('main.png', f & ROAD ? PEBBLES : l[Math.floor(mix(x, y, 1) * l.length)]);
      if (tile) g.drawImage(art.image, ...tile, T, T, px, py, T, T);
      if (tile && f & ROAD) return;
      if (f & ROAD) { g.fillStyle = '#c9b48a'; g.fillRect(px, py, T, T); return; }
      if (!tile) { g.fillStyle = mix(x, y, 1) > 0.5 ? '#ffffff10' : '#00000014'; g.fillRect(px, py, T, T); }
      if (scenery(g, decor, x, y, px, py)) return;
      if (f & SOLID) { g.fillStyle = '#00000059'; g.fillRect(px, py, T, T); g.fillStyle = '#ffffff26'; g.beginPath(); g.moveTo(px + 3, py + 13); g.lineTo(px + 8, py + 3); g.lineTo(px + 13, py + 13); g.fill(); }
      return;
    }
    const F = sheets.terrain.f;
    auto(g, terrain, F.Base[0], () => true, px, py);
    if (!t) return;
    // Lands overlap in a fixed order, so that each border is drawn once and by one of them.
    const under = Math.min(...[-1, 0, 1].flatMap(dy => [-1, 0, 1].map(dx => at(x + dx, y + dy) || 99)));
    if (under < t) auto(g, terrain, F[world.biomes[under - 1].tileset][0], (dx, dy) => at(x + dx, y + dy) !== 0, px, py);
    auto(g, terrain, F[world.biomes[t - 1].tileset][0], (dx, dy) => { const n = at(x + dx, y + dy); return n >= t; }, px, py);
    if (raw(x, y) & ROAD) { if (F.Road) auto(g, terrain, F.Road[0], (dx, dy) => (raw(x + dx, y + dy) & ROAD) !== 0, px, py); return; }
    scenery(g, decor, x, y, px, py);
  }

  /** A tree, a rock or the like, where there is one and a picture of it. */
  function scenery(g, decor, x, y, px, py) {
    const t = at(x, y);
    const inside = raw(x, y) & SOLID || [[1, 0], [-1, 0], [0, 1], [0, -1]].every(([dx, dy]) => at(x + dx, y + dy) === t);
    if (!inside || !decor) return false;
    const r = mix(x, y, 7), patch = mix(x >> 3, y >> 3, 3);
    let name = null;
    if (raw(x, y) & SOLID || !world.save.own && r < 0.03 + patch * 0.16) name = TREES[t - 1];
    else if (r > 0.95) { const l = world.biomes[t - 1].decor; name = l[Math.floor(mix(x, y, 9) * l.length)]; }
    const fr = name && sheets.decor.f[name];
    if (!fr) return false;
    const [sx, sy, sw, sh] = fr[Math.floor(mix(x, y, 11) * fr.length)];
    g.drawImage(decor, sx, sy, sw, sh, px + (T - sw) / 2, py + T - sh, sw, sh);
    return true;
  }

  const sprite = (...a) => figure(c, ...a);

  // Others in a shared world. The server says every few seconds where they are, and they walk there.
  let fellows = new Map();
  function meet(l) {
    const old = fellows;
    fellows = new Map((l || []).map(f => [f.n, Object.assign(old.get(f.n) || { x: f.x, y: f.y, dir: 'Down' }, { n: f.n, name: f.name, hero: f.hero, to: [f.x, f.y] })]));
  }
  function wander(f, dt) {
    const dx = f.to[0] - f.x, dy = f.to[1] - f.y, d = Math.hypot(dx, dy), v = world.speed * 1.2 * dt;
    f.moving = d > 1;
    if (!f.moving) return;
    if (d > 20 * T) { [f.x, f.y] = f.to; return; }
    f.x += dx / d * Math.min(v, d); f.y += dy / d * Math.min(v, d);
    f.dir = DIRS[(Math.round(Math.atan2(dy, dx) / (Math.PI / 4)) + 8) % 8];
  }
  function fellow(f, time) {
    sprite(guise(f.hero), (f.moving ? 'Walk' : 'Idle') + f.dir, f.x, f.y, time + f.n * 77, { color: '#7fd1ff' });
    c.font = '6px system-ui, sans-serif'; c.textAlign = 'center';
    const w = c.measureText(f.name).width + 6;
    c.fillStyle = '#16242bd0'; c.fillRect(f.x - w / 2, f.y + 4, w, 9);
    c.fillStyle = '#7fd1ff'; c.fillText(f.name, f.x, f.y + 11);
  }

  const spot = p => [(p.x + 0.5) * T, (p.y + 0.5) * T];

  function draw(time) {
    const dpr = devicePixelRatio || 1;
    const w = canvas.clientWidth, ht = canvas.clientHeight;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(ht * dpr)) { canvas.width = Math.round(w * dpr); canvas.height = Math.round(ht * dpr); }
    const zoom = Math.max(2, Math.round(Math.min(w, ht) / 280)) * dpr;
    const vw = canvas.width / zoom, vh = canvas.height / zoom;
    const cam = { x: Math.round((hero.x - vw / 2) * zoom) / zoom, y: Math.round((hero.y - vh / 2) * zoom) / zoom };
    c.imageSmoothingEnabled = false;
    c.setTransform(zoom, 0, 0, zoom, 0, 0);
    c.fillStyle = '#0054a2';
    c.fillRect(0, 0, vw, vh);
    c.translate(-cam.x, -cam.y);
    const S = BLOCK * T;
    for (let by = Math.floor(cam.y / S); by <= Math.floor((cam.y + vh) / S); by++) {
      for (let bx = Math.floor(cam.x / S); bx <= Math.floor((cam.x + vw) / S); bx++) {
        if (bx >= -1 && by >= -1 && bx <= N / BLOCK && by <= N / BLOCK) c.drawImage(block(bx, by), bx * S, by * S);
      }
    }
    if (goal) { c.strokeStyle = '#ffffffb0'; c.lineWidth = 1; c.beginPath(); c.arc(goal.x, goal.y, 3 + Math.sin(time / 120), 0, 7); c.stroke(); }
    const things = shown.map(p => [p, ...spot(p)]).filter(([, x, y]) => x > cam.x - 60 && x < cam.x + vw + 60 && y > cam.y - 40 && y < cam.y + vh + 90)
      .map(([p, x, y]) => ({ y, f: () => place(p, x, y) }));
    for (const r of roam.values()) things.push({ y: r.y, f: () => sprite(r.sheet, r.moving ? 'Walk' : 'Idle', r.x, r.y, time + r.id * 77, { flip: r.left, color: '#e4572e' }) });
    for (const f of fellows.values()) things.push({ y: f.y, f: () => fellow(f, time) });
    things.push({ y: under('fly') ? Infinity : hero.y, f: () => { c.globalAlpha = under('hide') ? 0.45 : 1; sprite(guise(save.hero), (hero.moving ? 'Walk' : 'Idle') + hero.dir, hero.x, hero.y - (under('fly') ? 8 : 0), time); c.globalAlpha = 1; } });
    things.sort((a, b) => a.y - b.y).forEach(t => t.f());
    // A mark over enemies that have seen the hero.
    c.font = 'bold 9px ui-monospace, monospace'; c.textAlign = 'center';
    for (const r of roam.values()) if (r.chase) { c.fillStyle = '#16242b'; c.fillRect(r.x - 3, r.y - 27, 6, 10); c.fillStyle = '#ffd75e'; c.fillText('!', r.x, r.y - 19); }
    // A star over those that a quest is after, and an arrow to where the followed one leads.
    for (const r of roam.values()) if ((r.quest || wanted.has(r.enemy)) && !r.chase) star(r.x, r.y - 23, 4.5);
    if (target) {
      const [x, y] = spot(target), dx = x - hero.x, dy = y - hero.y, far = Math.hypot(dx, dy), a = Math.atan2(dy, dx);
      if (Math.abs(dx) < vw / 2 - 12 && Math.abs(dy) < vh / 2 - 30) star(x, y - 42 + (calm() ? 0 : Math.sin(time / 250) * 2), 6);
      else {
        const k = Math.min((vw / 2 - 12) / Math.abs(dx || 1), (vh / 2 - 12) / Math.abs(dy || 1), 46 / far);
        c.save(); c.translate(hero.x + dx * k, hero.y - 6 + dy * k); c.rotate(a);
        c.fillStyle = '#ffd75e'; c.strokeStyle = '#16242b'; c.lineWidth = 1; c.beginPath(); c.moveTo(8, 0); c.lineTo(-5, 6); c.lineTo(-2, 0); c.lineTo(-5, -6); c.closePath(); c.fill(); c.stroke(); c.restore();
      }
    }
    // With the right amulet, what each enemy plays.
    if (world.sight) for (const r of roam.values()) [...(r.color || 'C')].forEach((l, i, a) => {
      c.fillStyle = DYE[l] || '#b9b4ad'; c.strokeStyle = '#16242b'; c.lineWidth = 0.6;
      c.beginPath(); c.arc(r.x + (i - (a.length - 1) / 2) * 5, r.y + 7, 2, 0, 7); c.fill(); c.stroke();
    });
    map(time);
  }

  function star(x, y, size) {
    c.beginPath();
    for (let i = 0; i < 10; i++) { const a = i * Math.PI / 5 - Math.PI / 2, r = i % 2 ? size * 0.45 : size; c.lineTo(x + Math.cos(a) * r, y + Math.sin(a) * r); }
    c.closePath(); c.fillStyle = '#ffd75e'; c.strokeStyle = '#16242b'; c.lineWidth = 1; c.fill(); c.stroke();
  }

  function place(p, x, y) {
    const [img, fr] = building(p);
    const cleared = p.boss && (save.beaten?.includes(p.boss) || world.cleared?.includes(p.boss));
    if (img && fr) { const [sx, sy, w, ht] = fr[p.id % fr.length]; c.globalAlpha = cleared ? 0.45 : 1; c.drawImage(img, sx, sy, w, ht, x - w / 2, y - ht + 12, w, ht); c.globalAlpha = 1; }
    else { c.fillStyle = { castle: '#7a1f3d', dungeon: '#3a3a44' }[p.kind] || '#f3e3bd'; c.fillRect(x - 12, y - 16, 24, 20); }
    c.font = '6px system-ui, sans-serif'; c.textAlign = 'center';
    const w = c.measureText(p.name).width + 6;
    c.fillStyle = '#16242bd0'; c.fillRect(x - w / 2, y + 13, w, 9);
    c.fillStyle = '#e9efe6'; c.fillText(p.name, x, y + 20);
  }

  const m = mini.getContext('2d');
  let land = null;
  function map(time) {
    if (!land) {
      land = Object.assign(document.createElement('canvas'), { width: N, height: N });
      const l = land.getContext('2d'), d = l.createImageData(N, N), hue = ['16405f', ...world.biomes.map(b => b.color)].map(v => parseInt(v, 16));
      tiles.forEach((t, i) => { const v = t & ROAD ? 0xd8c8a0 : hue[t & LAND]; d.data.set([v >> 16, v >> 8 & 255, v & 255, 255], i * 4); });
      l.putImageData(d, 0, 0);
      const k = N / 160;
      for (const p of shown) { if (p.kind === 'dungeon' || p.kind === 'town' && N > 160) continue; l.fillStyle = p.kind === 'castle' ? '#ff3b6b' : '#ffffff'; const s = (p.kind === 'town' ? 3 : 5) * k; l.fillRect(p.x - k, p.y - k, s, s); }
    }
    m.drawImage(land, 0, 0);
    const k = N / 160;
    if (target) { m.fillStyle = '#ff5dd2'; m.fillRect(target.x - 4 * k, target.y - 4 * k, 8 * k, 8 * k); }
    for (const f of fellows.values()) { m.fillStyle = '#7fd1ff'; m.fillRect(f.x / T - 2 * k, f.y / T - 2 * k, 4 * k, 4 * k); }
    if (Math.floor(time / 300) % 3) { m.fillStyle = '#ffd75e'; m.fillRect(hero.x / T - 3 * k, hero.y / T - 3 * k, 6 * k, 6 * k); }
  }

  /** Moves something, sliding along the shore when the way is blocked. */
  function step(o, dx, dy, fly) {
    const ok = (x, y) => fly ? at(Math.floor(x / T), Math.floor(y / T)) !== undefined : walk(x, y);
    if (ok(o.x + dx, o.y + dy)) { o.x += dx; o.y += dy; return true; }
    if (dx && ok(o.x + dx, o.y)) { o.x += dx; return true; }
    if (dy && ok(o.x, o.y + dy)) { o.y += dy; return true; }
    return false;
  }

  function update(dt, time) {
    for (const f of fellows.values()) wander(f, dt);
    let dx = 0, dy = 0;
    if (held.has('left')) dx--; if (held.has('right')) dx++; if (held.has('up')) dy--; if (held.has('down')) dy++;
    if (dx || dy) goal = null;
    else if (goal) { dx = goal.x - hero.x; dy = goal.y - hero.y; if (Math.hypot(dx, dy) < 2) { goal = null; dx = dy = 0; } }
    const d = Math.hypot(dx, dy);
    hero.moving = d > 0;
    if (d) {
      const v = world.speed * (world.pace || 1) * (under('sprint') ? 2 : 1) * dt;
      if (!step(hero, dx / d * v, dy / d * v, under('fly'))) goal = null;
      hero.dir = DIRS[(Math.round(Math.atan2(dy, dx) / (Math.PI / 4)) + 8) % 8];
    }
    for (const r of roam.values()) {
      const ex = hero.x - r.x, ey = hero.y - r.y, e = Math.hypot(ex, ey);
      r.chase = (r.quest || e < 6.5 * T) && time > r.awake && !under('hide');
      if (time > r.turn) { const a = Math.random() * 7; r.turn = time + 900 + Math.random() * 2200; r.vx = Math.random() < 0.4 ? 0 : Math.cos(a); r.vy = r.vx ? Math.sin(a) : 0; }
      const [vx, vy, v] = r.chase ? [ex / e, ey / e, r.speed * 1.25] : [r.vx, r.vy, r.speed * 0.5];
      r.moving = !!(vx || vy) && step(r, vx * v * dt, vy * v * dt, r.fly);
      if (vx) r.left = vx < 0;
      if (e < 11 && time > r.awake && !busy && !under('hide')) { fight(r.id, r); return; }
    }
    const p = shown.find(p => { const [x, y] = spot(p); return Math.hypot(x - hero.x, y - hero.y) < 30; }) || null;
    if (p !== near) {
      near = p;
      enter.hidden = !p;
      if (p) enter.textContent = `Enter ${p.name}`;
    }
  }

  /** The quests underway: whom they are after, and where the one that is followed leads. */
  function learn(q) {
    quests = q || [];
    wanted = new Set(quests.flatMap(q => q.foes || []));
    task.show(quests);
  }
  /** The closest place that the followed quest leads to. */
  function aim() {
    const go = new Set(quests.find(q => q.track)?.places || []);
    target = null;
    let best = Infinity;
    if (go.size) for (const p of world.places) if (go.has(p.id) && !p.hidden) { const [x, y] = spot(p), e = Math.hypot(x - hero.x, y - hero.y); if (e < best) { best = e; target = p; } }
  }

  /** What quests have to say about what just happened. */
  async function heard(s, out) {
    if (out?.hidden) {
      const off = new Set(out.hidden);
      for (const p of world.places) p.hidden = off.has(p.id);
      shown = world.places.filter(p => !p.hidden); land = null;
    }
    if (out?.quests) learn(out.quests);
    if (s.inside) { leave(onDungeon); return; }
    if (Math.hypot(s.x - hero.x, s.y - hero.y) > 3 * T) { hero.x = s.x; hero.y = s.y; goal = null; }
    take(s);
    const t = out?.turn || {}, r = t.reward;
    if (out?.talk) { held.clear(); goal = null; }
    talk(speech, out?.talk, answer);
    if (t.text) toast(rich(t.text).map(x => x.textContent ?? x).join(''));
    if (r?.cards || r?.items) await spoils(r, 'You get something');
    else if (r && (r.gold || r.shards || r.life)) toast('You get ' + new Intl.ListFormat('en').format([r.gold && `${r.gold} gold`, r.shards && `${r.shards} mana shard${r.shards > 1 ? 's' : ''}`, r.life && `${r.life} more life for good`].filter(Boolean)));
  }
  const ask = guard(async body => {
    if (busy || stopped) return;
    busy = true;
    try { const { save: s, out } = await api('adventure/dungeon', { x: hero.x, y: hero.y, ...body }); await heard(s, out); } finally { busy = false; }
  });
  const answer = n => ask({ do: 'answer', answer: n });

  function take(s) {
    save = s;
    life.textContent = `${s.life}/${s.max}`; gold.textContent = s.gold; shards.textContent = s.shards || 0;
    (world.knacks || []).forEach((k, i) => { knacks.children[i].disabled = k.shards > (s.shards || 0); }); wins.textContent = s.wins;
    const now = performance.now(), old = roam;
    roam = new Map();
    for (const r of s.roam || []) roam.set(r.id, old.get(r.id) || { ...r, turn: 0, awake: now + 1500, vx: 0, vy: 0 });
  }

  /** Tells the server where the hero is. The reply is only who came and who went, unless a quest has something to say. */
  let told = '', lost = true;
  async function walked() {
    const all = lost;
    told = hero.x + ' ' + hero.y; lost = true;
    const r = await api('adventure/move', { x: +hero.x.toFixed(1), y: +hero.y.toFixed(1), ...(all && { all }) });
    lost = false;
    if (r.save) return r;
    meet(r.with);
    if (!r.came && !r.gone) return { save };
    return { save: { ...save, roam: (save.roam || []).filter(x => !r.gone?.includes(x.id)).concat(r.came || []) } };
  }
  const report = guard(async () => {
    if (busy || stopped || !speech.hidden) return;
    const { save: s, out } = await walked();
    if (stopped) return;
    if (out) await heard(s, out); else take(s);
    aim();
  });

  const fight = guard(async (id, foe) => {
    busy = true;
    try {
      const { out } = await api('adventure/duel', { roam: id, x: hero.x, y: hero.y });
      if (!calm()) await canvas.animate({ filter: ['none', 'brightness(2.5)', 'none', 'brightness(2.5)', 'brightness(0)'], scale: [1, 1, 1.05, 1.1, 1.6] }, { duration: 650 }).finished;
      leave(() => onDuel(out.game));
    } catch (e) {
      if (foe) roam.delete(foe.id);
      throw e;
    } finally { busy = false; }
  });

  /** Uses something that is worn. The server decides what comes of it. */
  const use = guard(async k => {
    if (busy || stopped) return;
    busy = true;
    try {
      const { save: s, out } = await api('adventure/items', { do: 'use', id: k.id, x: hero.x, y: hero.y });
      const u = out.used;
      if (u.kind) {
        magic[u.kind] = performance.now() + u.seconds * 1000;
        if (u.kind === 'fly') setTimeout(touchDown, u.seconds * 1000 + 50);
      } else if (Math.hypot(s.x - hero.x, s.y - hero.y) > 3 * T) { hero.x = s.x; hero.y = s.y; goal = null; }
      take(s);
      toast(u.text);
    } finally { busy = false; }
  });
  /** Whoever is over the sea or a mountain when they can no longer fly comes down on the closest land. */
  function touchDown() {
    if (stopped || under('fly') || walk(hero.x, hero.y)) return;
    let best = Infinity, to = null;
    const tx = Math.floor(hero.x / T), ty = Math.floor(hero.y / T);
    for (let r = 1; r < N && !to; r++) for (let y = ty - r; y <= ty + r; y++) for (let x = tx - r; x <= tx + r; x++) {
      const px = (x + 0.5) * T, py = (y + 0.5) * T, e = Math.hypot(px - hero.x, py - hero.y);
      if (e < best && walk(px, py)) { best = e; to = [px, py]; }
    }
    if (to) { [hero.x, hero.y] = to; goal = null; }
  }

  const visit = guard(async () => {
    if (!near || busy || enter.hidden || !speech.hidden) return;
    busy = true;
    try {
      const { save: s, out } = await walked();
      if (out) { await heard(s, out); if (out.talk) return; } // first hear them out
      const { out: town } = await api('adventure/dungeon', { do: 'enter' });
      if (town.turn?.text) toast(town.turn.text);
      leave(onDungeon);
    } finally { busy = false; }
  });

  const KEY = { ArrowLeft: 'left', a: 'left', ArrowRight: 'right', d: 'right', ArrowUp: 'up', w: 'up', ArrowDown: 'down', s: 'down' };
  const down = e => {
    if (!speech.hidden || document.querySelector('dialog[open]') || e.metaKey || e.ctrlKey) return;
    const k = KEY[e.key] || KEY[e.key.toLowerCase()];
    if (k) { held.add(k); e.preventDefault(); } else if (world.knacks?.[+e.key - 1]) use(world.knacks[+e.key - 1]);
  };
  const up = e => held.delete(KEY[e.key] || KEY[e.key.toLowerCase()]);
  const blur = () => held.clear();
  const point = e => {
    const r = canvas.getBoundingClientRect(), dpr = devicePixelRatio || 1;
    const zoom = Math.max(2, Math.round(Math.min(r.width, r.height) / 280));
    goal = { x: hero.x + (e.clientX - r.left - r.width / 2) / zoom, y: hero.y + (e.clientY - r.top - r.height / 2) / zoom };
  };
  canvas.addEventListener('touchstart', e => e.preventDefault(), { passive: false }); // or a held finger starts to select text on an iPhone
  canvas.addEventListener('pointerdown', e => { if (!speech.hidden) return; canvas.setPointerCapture(e.pointerId); finger = e.pointerId; point(e); });
  canvas.addEventListener('pointermove', e => { if (e.buttons && e.pointerId === finger && speech.hidden) point(e); }); // one that is still down from walking out of a town leads nowhere
  addEventListener('keydown', down); addEventListener('keyup', up); addEventListener('blur', blur);

  let last = performance.now(), sent = last;
  function frame(time) {
    if (stopped) return;
    const dt = Math.min((time - last) / 1000, 0.1);
    last = time;
    if (!busy && speech.hidden && !document.querySelector('dialog[open]')) {
      update(dt, time);
      if (time - sent > (told !== hero.x + ' ' + hero.y ? 1000 : save.realm ? 5000 : Infinity)) { sent = time; report(); }
    }
    draw(time);
    requestAnimationFrame(frame);
  }
  function stop() {
    stopped = true;
    removeEventListener('keydown', down); removeEventListener('keyup', up); removeEventListener('blur', blur);
  }
  function leave(then) { if (stopped) return; stop(); then(); }

  take(save); meet(world.with);
  requestAnimationFrame(frame);
  learn(world.quests); aim();
  const begin = () => { if (save.says?.length) ask({ do: 'look' }); };
  if (save.reward) spoils(save.reward, '', save.level).then(() => api('adventure/seen', {})).then(begin).catch(() => {}); else begin();

  return stop;
}

/** The player's sheet. Not every people of Forge has pictures here: then it is a human. */
export const guise = hero => sheets[hero] || !sheets.human_m ? hero : /_f$/.test(hero) ? 'human_f' : 'human_m';

/** Draws somebody, or a dot while there are no pictures of them. */
export function figure(c, sheet, anim, x, y, time, opts = {}) {
  const img = image(sheet), f = sheets[sheet]?.f;
  // Not every way of looking may have a picture: then it is the other pace, the mirror image, or the closest there is.
  const [, pace, dir] = /^(Walk|Idle)(.*)/.exec(anim), other = pace === 'Walk' ? 'Idle' : 'Walk';
  const turned = dir.replace(/Left|Right/, d => d === 'Left' ? 'Right' : 'Left'), side = dir.replace(/(Left|Right)(Up|Down)/, '$1');
  const pick = f && [[pace + dir], [other + dir], [pace + turned, 1], [other + turned, 1], [pace + side], [other + side], [pace], [other], [Object.keys(f)[0]]].find(([k]) => f[k]);
  const fr = pick && f[pick[0]];
  if (!img || !fr) {
    c.fillStyle = opts.color || '#f2b632';
    c.beginPath(); c.arc(x, y - 5, 6, 0, 7); c.fill();
    return;
  }
  const [sx, sy, w, ht] = fr[Math.floor(time / 160) % fr.length];
  c.save();
  c.translate(Math.round(x), Math.round(y));
  if (!opts.flip !== !pick[1]) c.scale(-1, 1);
  c.drawImage(img, sx, sy, w, ht, -w / 2, -ht + 3, w, ht);
  c.restore();
}

export const DYE = { W: '#f8f3d6', U: '#3b8fd9', B: '#3a3340', R: '#d9442f', G: '#3a9a4f' };

/** Shows what a duel or a find has brought, until the player has seen it. */
export async function spoils(r, title, level) {
  const { fetchFaces, cardButton } = await import('./cards.js');
  await fetchFaces(r.cards || []);
  const list = l => new Intl.ListFormat('en').format(l.filter(Boolean));
  const more = [(title || r.arena) && r.gold > 0 && `${r.gold} gold`, r.shards > 0 && `${r.shards} mana shard${r.shards > 1 ? 's' : ''}`, r.life > 0 && `${r.life} more life for good`, ...(r.items || [])];
  await new Promise(done => {
    const d = dialog(h('h2', null, title || (r.won ? `You beat ${r.enemy}` : `${r.enemy} won`)),
      r.arena && h('p', null, { on: 'You are through to the next round.', won: 'You won the arena!', lost: 'You are out of the arena, but nothing else is lost.' }[r.arena]),
      !title && !r.arena && h('p', null, r.won ? `You take ${r.gold} gold${r.cards ? ' and these cards' : ''}.${r.boss && !level ? ' Your life total grows by 5.' : ''}` : `You lose ${[-r.gold > 0 && `${-r.gold} gold`, r.hurt > 0 && `${r.hurt} life`].filter(Boolean).join(' and ') || 'nothing'}` + (r.hurt ? '.' : ', and wake up in town, rested.')),
      more.some(Boolean) && h('p', null, (title ? 'You get ' : 'You also get ') + list(more) + '.'),
      r.broke && h('p', null, `Your ${r.broke} cracked. It does nothing until you repair it, under Items.`),
      h('div.grid', null, ...(r.cards || []).map(n => cardButton(n))),
      h('div.buttons', null, h('button.main', { type: 'button', onclick: () => d.close() }, 'Continue')));
    d.addEventListener('close', done);
  });
}
