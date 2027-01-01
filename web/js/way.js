// The way across a floor: where somebody can stand, and how they get somewhere.
export const T = 16, C = 2; // a tile, and a step of the way that is looked for

/** What can be walked on, from the walls as the server sends them. */
export function ground(s) {
  const gw = s.w * T / C, gh = s.h * T / C, pw = s.w * T, ph = s.h * T;
  // Where the middle of somebody's feet cannot be, in steps of C units.
  const shut = new Uint8Array(gw * gh), walls = Array.from({ length: s.w * s.h }, () => []);
  for (const [x, y, w, ht] of (s.walls || []).map(r => r.map(v => v / 10))) {
    for (let ty = Math.max(0, Math.floor(y / T)); ty < s.h && ty * T < y + ht; ty++) for (let tx = Math.max(0, Math.floor(x / T)); tx < s.w && tx * T < x + w; tx++) walls[ty * s.w + tx].push([x, y, w, ht]);
    for (let gy = Math.max(0, Math.floor(y / C)); gy < gh && gy * C + C / 2 - 6.4 < y + ht; gy++) {
      if (gy * C + C / 2 <= y) continue;
      for (let gx = Math.max(0, Math.floor((x - 5) / C)); gx < gw && gx * C + C / 2 - 5 < x + w; gx++) if (gx * C + C / 2 + 5 > x) shut[gy * gw + gx] = 1;
    }
  }
  function wall(x, y, w, ht) {
    if (x < 0 || y < 0 || x + w > pw || y + ht > ph) return true;
    for (let ty = Math.floor(y / T); ty * T < y + ht; ty++) for (let tx = Math.floor(x / T); tx * T < x + w; tx++) {
      if ((walls[ty * s.w + tx] || []).some(r => r[0] < x + w && x < r[0] + r[2] && r[1] < y + ht && y < r[1] + r[3])) return true;
    }
    return false;
  }
  return { w: gw, h: gh, shut, wall, open: (x, y) => !wall(x - 5, y - 6.4, 10, 6.4) };
}

/** Whether somebody who stands at x, y touches t. */
export const over = (t, x, y, by = 0) => t.x + by < x + 5 && x - 5 < t.x + t.w - by && t.y + by < y && y - 6.4 < t.y + t.h - by;

/** From a step close to t straight on until they touch it, if no wall is in between: the spot, or null. */
function straight(g, x, y, t) {
  const tx = t.x + t.w / 2, ty = t.y + t.h / 2 + 3.2, d = Math.hypot(tx - x, ty - y);
  for (let i = 0.5; i <= d && i < 24; i += 0.5) {
    const px = x + (tx - x) * i / d, py = y + (ty - y) * i / d;
    if (!g.open(px, py)) return null;
    if (over(t, px, py, 0.3)) return [px, py];
  }
  return null;
}

/** The shortest way to a spot, or to the closest one that can be reached. With door, the way ends where that is touched.
    It goes around the things in shy, unless there is no other way. */
export function route(g, hero, x, y, door, shy = []) {
  shy = shy.filter(t => t !== door && !over(t, hero.x, hero.y));
  const around = search(g, hero, x, y, door, shy);
  if (!shy.length || around.there) return around.way;
  const through = search(g, hero, x, y, door, []);
  return through.there ? through.way : around.way;
}

function search(g, hero, x, y, door, shy) {
  if (door) { x = door.x + door.w / 2; y = door.y + door.h / 2; }
  const { w, h: ht, shut } = g, cell = (x, y) => Math.max(0, Math.min(ht - 1, Math.floor(y / C))) * w + Math.max(0, Math.min(w - 1, Math.floor(x / C)));
  const to = cell(x, y), tx = to % w, ty = Math.floor(to / w), from = new Int32Array(w * ht).fill(-1);
  let start = cell(hero.x, hero.y);
  if (shut[start]) { // between two steps: begin at a free one beside
    const hx = start % w, hy = Math.floor(start / w);
    let best = 9;
    for (let j = hy - 2; j <= hy + 2; j++) for (let i = hx - 2; i <= hx + 2; i++) { const e = Math.hypot(i - hx, j - hy); if (i >= 0 && j >= 0 && i < w && j < ht && !shut[j * w + i] && e < best) { best = e; start = j * w + i; } }
  }
  const list = [start], at = n => [(n % w + 0.5) * C, (Math.floor(n / w) + 0.5) * C];
  from[start] = start;
  let near = start, dist = Infinity, last = null, there = false;
  for (let i = 0; i < list.length; i++) {
    const n = list[i], ax = n % w, ay = Math.floor(n / w), [px, py] = at(n);
    if (door && (over(door, px, py, 1) || over(door, px, py, -12) && (last = straight(g, px, py, door)))) { near = n; there = true; break; }
    const e = Math.hypot(ax - tx, ay - ty);
    if (e < dist) { dist = e; near = n; if (!e && !door) { there = true; break; } }
    for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [1, -1], [-1, 1], [-1, -1]]) {
      const nx = ax + dx, ny = ay + dy, m = ny * w + nx;
      if (nx < 0 || ny < 0 || nx >= w || ny >= ht || shut[m] || from[m] >= 0 || dx && dy && (shut[ay * w + nx] || shut[ny * w + ax]) || shy.some(t => over(t, ...at(m)))) continue;
      from[m] = n; list.push(m);
    }
  }
  const out = last ? [last] : [];
  for (let n = near; n !== start; n = from[n]) out.push(at(n));
  return { way: out.reverse(), there };
}
