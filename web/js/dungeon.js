// The inside of a dungeon or castle. As on the world map, the browser moves everybody,
// and the server decides what comes of walking into something.
import { h, api, guard, toast, calm } from './util.js';
import { guise, loadArt, loadTiles, image, figure, mix, spoils, DYE } from './map.js';

const T = 16, C = 4; // a tile, and a step of the way that is looked for
const SIGNS = { shop: '🛒', inn: '🛏', spellsmith: '⚒', shardtrader: '💎', arena: '⚔' };
const DIRS = ['Right', 'RightDown', 'Down', 'LeftDown', 'Left', 'LeftUp', 'Up', 'RightUp'];

export async function dungeon(root, { onDuel, onWorld, onPlace, onDeck, onItems, onMenu }) {
  const [art] = await Promise.all([loadTiles(), loadArt()]);
  const first = await api('adventure/dungeon', { do: 'look' });
  let save = first.save, info = first.out, floor, solid, picture, small, things = new Map();
  const hero = { x: 0, y: 0, dir: 'Down', moving: false };
  let way = [], busy = false, stopped = false, back = null, touching = new Set(), fresh = 0, aim = 0;
  const held = new Set(), magic = {};
  const under = kind => (magic[kind] || 0) > performance.now();

  const canvas = h('canvas.world', { tabIndex: 0, 'aria-label': 'Dungeon. Move with the arrow keys or by clicking.' });
  const mini = h('canvas.mini', { 'aria-hidden': 'true' });
  const life = h('b'), gold = h('b'), shards = h('b'), knacks = h('div.knacks');
  const inn = h('button', { type: 'button', hidden: true, onclick: () => { const t = [...things.values()].find(t => t.kind === 'inn'); if (t) away(() => onPlace(t.id)); } }, 'Inn');
  const speech = h('div.speech', { hidden: true, role: 'dialog', 'aria-label': 'Conversation' });
  const name = h('div.floorname', { role: 'status' });
  root.replaceChildren(h('div.over.under', null, canvas,
    h('header.hud', null, h('span.stat.lifestat', null, 'Life ', life), h('span.stat', null, 'Gold ', gold), h('span.stat', null, 'Shards ', shards),
      h('button', { type: 'button', onclick: () => away(() => onDeck(floor.town)) }, 'Deck'), h('button', { type: 'button', onclick: () => away(onItems) }, 'Items'), inn,
      h('button', { type: 'button', title: 'Go back to the world map', onclick: () => leave() }, 'Leave'), h('button', { type: 'button', onclick: () => away(onMenu) }, 'Menu')),
    mini, name, knacks, speech));
  const c = canvas.getContext('2d'), m = mini.getContext('2d');

  // --- the floor

  function build(s) {
    floor = s;
    floor.pw = s.w * T; floor.ph = s.h * T;
    // Where the middle of somebody's feet cannot be, in steps of four units.
    const gw = s.w * T / C, gh = s.h * T / C;
    solid = { w: gw, h: gh, shut: new Uint8Array(gw * gh), walls: Array.from({ length: s.w * s.h }, () => []) };
    for (const [x, y, w, ht] of (s.walls || []).map(r => r.map(v => v / 10))) {
      for (let ty = Math.max(0, Math.floor(y / T)); ty < s.h && ty * T < y + ht; ty++) for (let tx = Math.max(0, Math.floor(x / T)); tx < s.w && tx * T < x + w; tx++) solid.walls[ty * s.w + tx].push([x, y, w, ht]);
      for (let gy = Math.max(0, Math.floor(y / C)); gy < gh && gy * C + C / 2 - 6.4 < y + ht; gy++) {
        if (gy * C + C / 2 <= y) continue;
        for (let gx = Math.max(0, Math.floor((x - 5) / C)); gx < gw && gx * C + C / 2 - 5 < x + w; gx++) if (gx * C + C / 2 + 5 > x) solid.shut[gy * gw + gx] = 1;
      }
    }
    picture = Object.assign(document.createElement('canvas'), { width: floor.pw, height: floor.ph });
    const g = picture.getContext('2d');
    small = Object.assign(document.createElement('canvas'), { width: s.w, height: s.h });
    const l = small.getContext('2d'), d = l.createImageData(s.w, s.h);
    g.fillStyle = '#0b0d12'; g.fillRect(0, 0, floor.pw, floor.ph);
    // Layer by layer: the tile where there is a picture of it, and otherwise its average color.
    const kinds = (s.tiles || []).map(([name, n, r, gr, b, a]) => ({ at: art.at(name, n), rgb: [r, gr, b], a }));
    const bare = new Uint8Array(s.w * s.h).fill(1); // where walls are not to be seen in a picture
    for (const layer of (s.layers || []).map(l => Uint8Array.from(atob(l), x => x.charCodeAt(0)))) {
      for (let i = 0; i < s.w * s.h; i++) {
        const v = layer[2 * i] | layer[2 * i + 1] << 8, k = kinds[(v & 0x1fff) - 1], x = i % s.w, y = Math.floor(i / s.w);
        if (!k) continue;
        if (k.at) {
          g.save();
          g.translate(x * T + T / 2, y * T + T / 2);
          if (v & 0x8000) g.scale(-1, 1);
          if (v & 0x4000) g.scale(1, -1);
          if (v & 0x2000) g.transform(0, 1, 1, 0, 0, 0);
          g.drawImage(art.image, ...k.at, T, T, -T / 2, -T / 2, T, T);
          g.restore();
          bare[i] = 0;
        } else {
          g.fillStyle = `rgb(${k.rgb.join(' ')} / ${k.a / 255})`; g.fillRect(x * T, y * T, T, T);
          if (k.a > 200 && !art.image) { g.fillStyle = mix(x, y, 1) > 0.5 ? '#ffffff0d' : '#00000014'; g.fillRect(x * T, y * T, T, T); }
          if (k.a > 60) bare[i] = 1;
        }
        const o = d.data.subarray(4 * i, 4 * i + 4);
        for (let j = 0; j < 3; j++) o[j] = (k.rgb[j] * k.a + o[j] * (255 - k.a)) / 255;
        o[3] = Math.max(o[3], k.a);
      }
    }
    g.save();
    g.beginPath();
    for (let i = 0; i < bare.length; i++) if (bare[i]) g.rect(i % s.w * T, Math.floor(i / s.w) * T, T, T);
    g.clip();
    g.fillStyle = '#0b0d12a8';
    g.beginPath();
    for (const r of s.walls || []) g.rect(...r.map(v => v / 10));
    g.fill('nonzero');
    // A lighter edge on top of each wall, where there is ground above it.
    g.fillStyle = '#ffffff2e';
    for (const r of s.walls || []) { const [x, y, w] = r.map(v => v / 10); for (let i = 0; i < w; i += 2) if (!wall(x + i, y - 2, 2, 1)) g.fillRect(x + i, y, 2, 1); }
    g.restore();
    l.putImageData(d, 0, 0);
    l.fillStyle = '#0b0d1299';
    l.beginPath();
    for (const r of s.walls || []) l.rect(...r.map(v => v / 10 / T));
    l.fill('nonzero');
    const k = Math.max(1, Math.floor(160 / Math.max(s.w, s.h)));
    mini.width = s.w * k; mini.height = s.h * k; mini.k = k;
    things = new Map(); way = []; back = null; touching = new Set(); fresh = performance.now() + 700;
    name.replaceChildren(h('b', null, s.name || ''), ...(s.effects || []).map(t => h('span', null, t)));
  }

  const over = t => t.x < hero.x + 5 && hero.x - 5 < t.x + t.w && t.y < hero.y && hero.y - 6.4 < t.y + t.h;

  function wall(x, y, w, ht) {
    if (x < 0 || y < 0 || x + w > floor.pw || y + ht > floor.ph) return true;
    for (let ty = Math.floor(y / T); ty * T < y + ht; ty++) for (let tx = Math.floor(x / T); tx * T < x + w; tx++) {
      if ((solid.walls[ty * floor.w + tx] || []).some(r => r[0] < x + w && x < r[0] + r[2] && r[1] < y + ht && y < r[1] + r[3])) return true;
    }
    return false;
  }
  const open = (x, y) => !wall(x - 5, y - 6.4, 10, 6.4);

  /** What the server says is on the floor. Whoever was there already keeps walking where they are. */
  function people(s) {
    const old = things;
    things = new Map();
    for (const t of s.things) things.set(t.id, Object.assign(old.get(t.id) || { px: t.x + t.w / 2, py: t.y + t.h, step: 0, rest: 0, awake: 0 }, { still: false }, t));
  }

  function take(out, s, place) {
    save = s; info = { ...info, ...out };
    life.textContent = `${s.life}/${s.max}`; gold.textContent = s.gold; shards.textContent = s.shards || 0;
    knacks.replaceChildren(...(info.knacks || []).map((k, i) => h('button', { type: 'button', title: k.text, disabled: k.shards > (s.shards || 0), onclick: () => use(k) }, `${k.name} · ${k.shards} (${i + 1})`)));
    if (!out.scene) return;
    if (out.scene.layers || !floor) { build(out.scene); place = true; }
    people(out.scene);
    inn.hidden = !floor.town || !out.scene.things.some(t => t.kind === 'inn');
    if (place) {
      hero.x = s.inside.x; hero.y = s.inside.y;
      // Whoever comes out of a shop stands in its door, and is not to go in again at once.
      for (const t of things.values()) if (SIGNS[t.kind] && over(t)) touching.add(t.id);
    }
    say(out.scene.talk);
  }

  // --- what happens

  const call = body => api('adventure/dungeon', { x: hero.x, y: hero.y, ...body });

  async function came({ save: s, out }) {
    take(out, s);
    const t = out.turn || {};
    if (t.left) { away(onWorld); return; }
    if (t.open) { away(() => onPlace(t.open)); return; }
    if (out.scene?.talk && back) { // nobody walks through what stops them, not even by loading the page again
      [hero.x, hero.y] = back; way = [];
      call({ do: 'walk' }).catch(() => {});
    }
    if (t.text) toast(t.text);
    if (t.reward) {
      const r = t.reward;
      if (r.cards || r.items) await spoils(r, 'You find something');
      else if (r.gold || r.shards || r.life) toast('You find ' + new Intl.ListFormat('en').format([r.gold && `${r.gold} gold`, r.shards && `${r.shards} mana shard${r.shards > 1 ? 's' : ''}`, r.life && `${r.life} more life for good`].filter(Boolean)));
    }
    if (t.fight) await fight(t.fight);
  }

  const act = guard(async body => {
    if (busy || stopped) return;
    busy = true;
    try { await came(await call(body)); } finally { busy = false; }
  });

  async function fight(id) {
    try {
      const { out } = await api('adventure/duel', { thing: id });
      if (!calm()) await canvas.animate({ filter: ['none', 'brightness(2.5)', 'none', 'brightness(2.5)', 'brightness(0)'], scale: [1, 1, 1.05, 1.1, 1.6] }, { duration: 650 }).finished;
      away(() => onDuel(out.game));
    } catch (e) {
      if (back) { [hero.x, hero.y] = back; way = []; }
      fresh = performance.now() + 3000; // time to get away from them
      throw e;
    }
  }

  const leave = () => act({ do: 'leave' });

  function say(t) {
    speech.hidden = !t;
    if (!t) return;
    held.clear(); way = [];
    speech.replaceChildren(...(t.who ? [h('h2', null, t.who)] : []), h('p', null, t.text),
      h('div.buttons', null, ...t.options.map((o, i) => h('button' + (i ? '' : '.main'), { type: 'button', disabled: !!o.off, onclick: () => act({ do: 'answer', answer: o.n }) }, o.text || 'Continue'))));
    speech.querySelector('button:not(:disabled)')?.focus({ preventScroll: true });
  }

  const use = guard(async k => {
    if (busy || stopped) return;
    busy = true;
    try {
      const { save: s, out } = await api('adventure/items', { do: 'use', id: k.id, x: hero.x, y: hero.y });
      if (out.used.kind) magic[out.used.kind] = performance.now() + out.used.seconds * 1000;
      toast(out.used.text);
      if (!s.inside) { away(onWorld); return; }
      take({}, s);
    } finally { busy = false; }
  });

  // --- walking

  function step(o, dx, dy, fly) {
    const ok = fly ? (x, y) => x > 5 && y > 7 && x < floor.pw - 5 && y < floor.ph : open;
    for (const [x, y] of [[o.x + dx, o.y + dy], [o.x + dx, o.y], [o.x, o.y + dy]]) {
      if ((x !== o.x || y !== o.y) && ok(x, y)) { o.x = x; o.y = y; return true; }
    }
    return false;
  }

  /** Looks for the shortest way to a spot, or to the closest one that can be reached. */
  function find(x, y) {
    // A tap on a shop or its sign means its door, and on a thing the thing.
    const door = [...things.values()].filter(t => t.kind !== 'enemy' && (SIGNS[t.kind] || t.kind === 'reward' || t.kind === 'entry') && x > t.x - 6 && x < t.x + t.w + 6 && y > t.y - 12 && y < t.y + t.h + 6)
      .sort((a, b) => Math.hypot(a.x + a.w / 2 - x, a.y + a.h / 2 - y) - Math.hypot(b.x + b.w / 2 - x, b.y + b.h / 2 - y))[0];
    aim = door?.id || 0;
    if (door) { x = door.x + door.w / 2; y = door.y + door.h / 2; touching.delete(door.id); }
    const { w, h: ht, shut } = solid, cell = (x, y) => Math.max(0, Math.min(ht - 1, Math.floor(y / C))) * w + Math.max(0, Math.min(w - 1, Math.floor(x / C)));
    const to = cell(x, y), tx = to % w, ty = Math.floor(to / w), from = new Int32Array(w * ht).fill(-1);
    let start = cell(hero.x, hero.y);
    if (shut[start]) { // between two steps: begin at a free one beside
      const hx = start % w, hy = Math.floor(start / w);
      let best = 9;
      for (let j = hy - 2; j <= hy + 2; j++) for (let i = hx - 2; i <= hx + 2; i++) { const e = Math.hypot(i - hx, j - hy); if (i >= 0 && j >= 0 && i < w && j < ht && !shut[j * w + i] && e < best) { best = e; start = j * w + i; } }
    }
    const list = [start];
    from[start] = start;
    let near = start, dist = Infinity;
    for (let i = 0; i < list.length; i++) {
      const at = list[i], ax = at % w, ay = Math.floor(at / w), e = door && (ax + 0.5) * C + 5 > door.x + 1 && (ax + 0.5) * C - 5 < door.x + door.w - 1 && (ay + 0.5) * C > door.y + 1 && (ay + 0.5) * C - 6.4 < door.y + door.h - 1 ? 0 : Math.hypot(ax - tx, ay - ty) + 0.1;
      if (e < dist) { dist = e; near = at; if (!e) break; }
      for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [1, -1], [-1, 1], [-1, -1]]) {
        const nx = ax + dx, ny = ay + dy, n = ny * w + nx;
        if (nx < 0 || ny < 0 || nx >= w || ny >= ht || shut[n] || from[n] >= 0 || dx && dy && (shut[ay * w + nx] || shut[ny * w + ax])) continue;
        from[n] = at; list.push(n);
      }
    }
    const out = [];
    for (let at = near; at !== start; at = from[at]) out.push([(at % w + 0.5) * C, (Math.floor(at / w) + 0.5) * C]);
    way = out.reverse();
  }

  function update(dt, time) {
    let dx = 0, dy = 0;
    const speed = info.speed * (info.pace || 1) * (under('sprint') ? 2 : 1);
    if (held.has('left')) dx--; if (held.has('right')) dx++; if (held.has('up')) dy--; if (held.has('down')) dy++;
    const ox = hero.x, oy = hero.y;
    let walks = way.length > 0;
    if (dx || dy) {
      way = []; walks = false;
      const d = Math.hypot(dx, dy);
      step(hero, dx / d * speed * dt, dy / d * speed * dt);
    } else {
      for (let left = speed * dt; way.length && left > 0;) {
        const [x, y] = way[0], d = Math.hypot(x - hero.x, y - hero.y), go = Math.min(d, left);
        if (d > 0.01 && !step(hero, (x - hero.x) / d * go, (y - hero.y) / d * go)) { way = []; break; }
        dx = x - ox; dy = y - oy; left -= go;
        if (go >= d - 0.01) way.shift();
      }
    }
    hero.moving = hero.x !== ox || hero.y !== oy;
    if (dx || dy) hero.dir = DIRS[(Math.round(Math.atan2(dy, dx) / (Math.PI / 4)) + 8) % 8];

    // On the way to something that was tapped, nobody turns in at another door.
    const passes = t => (SIGNS[t.kind] || t.kind === 'entry') && walks && t.id !== aim;
    const now = new Set();
    let hit = null;
    for (const t of things.values()) {
      if (t.kind === 'enemy' && !t.still) walkabout(t, dt, time);
      const [x, y, w, ht] = t.kind === 'enemy' ? [t.px - t.w / 2, t.py - t.h, t.w, t.h] : [t.x, t.y, t.w, t.h];
      if (!(x < hero.x + 5 && hero.x - 5 < x + w && y < hero.y && hero.y - 6.4 < y + ht)) continue;
      now.add(t.id);
      if (t.kind === 'enemy' ? !t.still && time > fresh && time > t.awake && !under('hide') : !touching.has(t.id) && !passes(t)) hit = hit || t;
    }
    touching = now;
    if (!now.size) back = [hero.x, hero.y];
    if (hit) { hit.awake = time + 2000; act({ do: 'touch', id: hit.id }); }
  }

  /** Enemies go their rounds until somebody comes too near. */
  function walkabout(t, dt, time) {
    const o = { x: t.px, y: t.py }, ex = hero.x - o.x, ey = hero.y - o.y, e = Math.hypot(ex, ey);
    t.chase = time > fresh && time > t.awake && !under('hide') && e < (t.chase ? t.pursue || 0 : t.threat || 0);
    let vx = 0, vy = 0;
    if (t.chase) { vx = ex / (e || 1); vy = ey / (e || 1); t.strayed = true; }
    else if (time > t.rest) {
      const p = t.way?.length ? t.way[t.step % t.way.length] : t.strayed ? [t.x + t.w / 2, t.y + t.h, 0] : null;
      if (p?.[2]) { t.rest = time + p[2] * 1000; t.step++; }
      else if (p) {
        const d = Math.hypot(p[0] - o.x, p[1] - o.y);
        if (d < 2) { t.step++; t.strayed = false; } else { vx = (p[0] - o.x) / d; vy = (p[1] - o.y) / d; }
      }
    }
    // They keep to their rounds even where the player could not walk.
    t.moving = !!(vx || vy);
    const v = (t.speed || 0) * dt;
    if (t.moving && t.chase) t.moving = step(o, vx * v, vy * v, t.fly); else { o.x += vx * v; o.y += vy * v; }
    if (vx) t.left = vx < 0;
    t.px = o.x; t.py = o.y;
  }

  // --- drawing

  function mark(t, time) {
    const x = t.x + t.w / 2, y = t.y + t.h / 2;
    c.lineWidth = 1;
    if (t.kind === 'entry') {
      c.fillStyle = t.out ? '#ffd75e40' : '#ffffff30'; c.fillRect(t.x, t.y, t.w, t.h);
      c.strokeStyle = t.out ? '#ffd75e' : '#ffffffa0'; c.strokeRect(t.x + 0.5, t.y + 0.5, t.w - 1, t.h - 1);
      c.font = '6px system-ui, sans-serif'; c.textAlign = 'center'; c.fillStyle = '#fff'; c.fillText(t.out ? 'Way out' : 'Door', x, y + 2);
    } else if (t.kind === 'portal') {
      c.beginPath(); c.ellipse(x, y, 6, 8, 0, 0, 7); c.fillStyle = t.still ? '#55505c' : '#7a3ff0'; c.fill(); c.strokeStyle = t.still ? '#8b8693' : '#d3b8ff'; c.stroke();
    } else if (t.kind === 'reward' && !t.hidden) {
      const b = calm() ? 0 : Math.sin(time / 300 + t.id) * 1;
      c.strokeStyle = '#16242b';
      if (t.name === 'gold') { c.fillStyle = '#ffd75e'; c.beginPath(); c.arc(x, y + b, 4, 0, 7); c.fill(); c.stroke(); }
      else if (t.name === 'shards') { c.fillStyle = '#6fd6ff'; c.beginPath(); c.moveTo(x, y - 6 + b); c.lineTo(x + 4, y + b); c.lineTo(x, y + 6 + b); c.lineTo(x - 4, y + b); c.closePath(); c.fill(); c.stroke(); }
      else if (t.name === 'item' || t.name === 'life') { c.fillStyle = '#c98b3c'; c.fillRect(x - 6, y - 4, 12, 9); c.strokeRect(x - 6, y - 4, 12, 9); c.fillStyle = '#ffe9a8'; c.fillRect(x - 1, y - 1, 2, 3); }
      else { c.fillStyle = '#f3e3bd'; c.fillRect(x - 4, y - 6 + b, 8, 11); c.strokeRect(x - 4, y - 6 + b, 8, 11); c.fillStyle = '#7a1f3d'; c.fillRect(x - 2.5, y - 4 + b, 5, 4); }
    } else if (t.kind === 'dialog' && t.name === 'gate') {
      c.strokeStyle = '#c9c4bb'; c.lineWidth = 1.5;
      for (let i = 2; i < t.w; i += 4) { c.beginPath(); c.moveTo(t.x + i, t.y); c.lineTo(t.x + i, t.y + t.h); c.stroke(); }
      c.beginPath(); c.moveTo(t.x, t.y + 4); c.lineTo(t.x + t.w, t.y + 4); c.stroke();
    } else if (SIGNS[t.kind]) {
      c.fillStyle = t.still ? '#8b8693' : '#f2b632'; c.strokeStyle = '#16242b'; c.beginPath(); c.roundRect(x - 7, y - 7, 14, 14, 3); c.fill(); c.stroke();
      c.font = '9px system-ui, sans-serif'; c.textAlign = 'center'; c.fillStyle = '#16242b'; c.fillText(SIGNS[t.kind], x, y + 3.5);
    } else if (t.kind === 'dialog' && !t.hidden) {
      c.fillStyle = '#ffffffd0'; c.beginPath(); c.roundRect(x - 6, y - 5, 12, 8, 3); c.fill();
      c.fillStyle = '#16242b'; c.font = 'bold 7px system-ui, sans-serif'; c.textAlign = 'center'; c.fillText('…', x, y + 1);
    }
  }

  function draw(time) {
    const dpr = devicePixelRatio || 1, w = canvas.clientWidth, ht = canvas.clientHeight;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(ht * dpr)) { canvas.width = Math.round(w * dpr); canvas.height = Math.round(ht * dpr); }
    const zoom = scale(w, ht) * dpr, vw = canvas.width / zoom, vh = canvas.height / zoom;
    const cam = { x: Math.round((hero.x - vw / 2) * zoom) / zoom, y: Math.round((hero.y - vh / 2) * zoom) / zoom };
    c.imageSmoothingEnabled = false;
    c.setTransform(zoom, 0, 0, zoom, 0, 0);
    c.fillStyle = '#0b0d12'; c.fillRect(0, 0, vw, vh);
    c.translate(-cam.x, -cam.y);
    c.drawImage(picture, 0, 0);
    if (way.length) { const [x, y] = way.at(-1); c.strokeStyle = '#ffffffb0'; c.lineWidth = 1; c.beginPath(); c.arc(x, y, 3 + Math.sin(time / 120), 0, 7); c.stroke(); }
    for (const t of things.values()) if (t.kind !== 'enemy') mark(t, time);
    const all = [...things.values()].filter(t => t.kind === 'enemy' && !t.still && !t.hidden).map(t => ({ y: t.py, f: () => {
      figure(c, t.sheet, t.moving ? 'Walk' : 'Idle', t.px, t.py - 3, time + t.id * 77, { flip: t.left, color: t.boss ? '#ff3b6b' : '#e4572e' });
      c.textAlign = 'center';
      if (t.chase) { c.font = 'bold 9px ui-monospace, monospace'; c.fillStyle = '#16242b'; c.fillRect(t.px - 3, t.py - 30, 6, 10); c.fillStyle = '#ffd75e'; c.fillText('!', t.px, t.py - 22); }
      if (Math.hypot(t.px - hero.x, t.py - hero.y) < 90) {
        c.font = '5.5px system-ui, sans-serif';
        const n = c.measureText(t.name).width + 5;
        c.fillStyle = '#16242bd0'; c.fillRect(t.px - n / 2, t.py + 1, n, 7.5); c.fillStyle = '#e9efe6'; c.fillText(t.name, t.px, t.py + 6.5);
        if (info.sight) [...(t.color || 'C')].forEach((l, i, a) => { c.fillStyle = DYE[l] || '#b9b4ad'; c.beginPath(); c.arc(t.px + (i - (a.length - 1) / 2) * 5, t.py + 12, 2, 0, 7); c.fill(); });
      }
    } }));
    all.push({ y: hero.y, f: () => { c.globalAlpha = under('hide') ? 0.45 : 1; figure(c, guise(save.hero), (hero.moving ? 'Walk' : 'Idle') + hero.dir, hero.x, hero.y - 3, time); c.globalAlpha = 1; } });
    all.sort((a, b) => a.y - b.y).forEach(t => t.f());
    // What the closest door leads to.
    const at = [...things.values()].filter(t => SIGNS[t.kind]).map(t => [Math.hypot(t.x + t.w / 2 - hero.x, t.y + t.h / 2 - hero.y), t]).filter(([d]) => d < 45).sort((a, b) => a[0] - b[0])[0]?.[1];
    if (at) {
      c.font = '6px system-ui, sans-serif'; c.textAlign = 'center';
      const x = at.x + at.w / 2, y = at.y - 7, n = c.measureText(at.name).width + 6;
      c.fillStyle = '#16242be8'; c.fillRect(x - n / 2, y - 7, n, 9); c.fillStyle = '#ffd75e'; c.fillText(at.name, x, y);
    }
    const k = mini.k;
    m.imageSmoothingEnabled = false;
    m.fillStyle = '#0b0d12'; m.fillRect(0, 0, mini.width, mini.height);
    m.drawImage(small, 0, 0, mini.width, mini.height);
    for (const t of things.values()) if (t.kind === 'entry') { m.fillStyle = t.out ? '#ffd75e' : '#fff'; m.fillRect(t.x / T * k, t.y / T * k, Math.max(2, t.w / T * k), Math.max(2, t.h / T * k)); }
    for (const t of things.values()) if (SIGNS[t.kind]) { m.fillStyle = '#f2b632'; m.fillRect(t.x / T * k, t.y / T * k, k + 1, k + 1); }
    if (Math.floor(time / 300) % 3) { m.fillStyle = '#ff5d8f'; m.fillRect(hero.x / T * k - 2, hero.y / T * k - 3, 5, 5); }
  }
  const scale = (w, ht) => Math.max(2, Math.round(Math.min(w, ht) / 240));

  // --- the player's hands

  const KEY = { ArrowLeft: 'left', a: 'left', ArrowRight: 'right', d: 'right', ArrowUp: 'up', w: 'up', ArrowDown: 'down', s: 'down' };
  const waits = () => !speech.hidden || document.querySelector('dialog[open]');
  const down = e => {
    if (waits() || e.metaKey || e.ctrlKey) return;
    const k = KEY[e.key] || KEY[e.key.toLowerCase()];
    if (k) { held.add(k); e.preventDefault(); } else if (info.knacks?.[+e.key - 1]) use(info.knacks[+e.key - 1]);
  };
  const up = e => held.delete(KEY[e.key] || KEY[e.key.toLowerCase()]);
  const blur = () => held.clear();
  let looked = 0;
  const point = e => {
    if (waits()) return;
    const r = canvas.getBoundingClientRect(), z = scale(r.width, r.height);
    find(hero.x + (e.clientX - r.left - r.width / 2) / z, hero.y + (e.clientY - r.top - r.height / 2) / z);
    looked = performance.now();
  };
  canvas.addEventListener('pointerdown', e => { canvas.setPointerCapture(e.pointerId); point(e); });
  canvas.addEventListener('pointermove', e => { if (e.buttons && performance.now() - looked > 120) point(e); });
  addEventListener('keydown', down); addEventListener('keyup', up); addEventListener('blur', blur);

  let last = performance.now(), sent = last;
  function frame(time) {
    if (stopped) return;
    const dt = Math.min((time - last) / 1000, 0.1);
    last = time;
    if (!busy && !waits()) {
      update(dt, time);
      if (time - sent > 1000 && !busy) { sent = time; if (hero.moving) call({ do: 'walk' }).catch(() => {}); }
    }
    draw(time);
    requestAnimationFrame(frame);
  }
  function stop() {
    stopped = true;
    removeEventListener('keydown', down); removeEventListener('keyup', up); removeEventListener('blur', blur);
  }
  function away(then) { if (stopped) return; stop(); then(); }

  take(first.out, first.save, true);
  requestAnimationFrame(frame);
  (async () => {
    if (save.reward) { await spoils(save.reward); api('adventure/seen', {}).catch(() => {}); }
    if (floor.fight) guard(() => fight(floor.fight))();
  })();
  return stop;
}
