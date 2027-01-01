// Runs in the page: taps everything on every floor that can be walked to, and returns what the
// hero does not get to. A treasure in a gap that is narrower than a step may stay out of reach.
async floors => {
  const { ground, over, route, T, C } = await import('/js/way.js');
  const out = [];
  let tried = 0, treasures = 0;
  for (const f of floors) {
    const g = ground(f), W = f.w * T, H = f.h * T;
    let start = null;
    for (const s of f.things.filter(t => t.kind === 'entry' || t.kind === 'portal')) for (let r = 0; r < 40 && !start; r += 2) for (let a = 0; a < 16 && !start; a++) {
      const x = Math.floor(s.x + s.w / 2 + r * Math.cos(a * Math.PI / 8)), y = Math.floor(s.y + s.h / 2 + r * Math.sin(a * Math.PI / 8));
      if (g.open(x, y) && !g.shut[Math.floor(y / C) * g.w + Math.floor(x / C)]) start = { x, y };
    }
    if (!start) { out.push(f.map + ': no way in'); continue; }
    const seen = new Uint8Array(W * H), list = [start.y * W + start.x];
    seen[list[0]] = 1;
    for (let i = 0; i < list.length; i++) for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
      const x = list[i] % W + dx, y = Math.floor(list[i] / W) + dy, m = y * W + x;
      if (x >= 0 && y >= 0 && x < W && y < H && !seen[m] && g.open(x, y)) { seen[m] = 1; list.push(m); }
    }
    const outs = f.things.filter(t => t.out), free = new Uint8Array(W * H), rest = [start.y * W + start.x]; // where one gets without leaving
    free[rest[0]] = 1;
    for (let i = 0; i < rest.length; i++) for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) {
      const x = rest[i] % W + dx, y = Math.floor(rest[i] / W) + dy, m = y * W + x;
      if (seen[m] && !free[m] && !outs.some(o => over(o, x, y, -2.5))) { free[m] = 1; rest.push(m); }
    }
    for (const t of f.things) {
      if (!list.some(m => over(t, m % W, Math.floor(m / W)))) continue;
      tried++;
      const way = route(g, start, 0, 0, t, outs), [x, y] = way.at(-1) || [start.x, start.y];
      if (!t.out && rest.some(m => over(t, m % W, Math.floor(m / W), 2)) && way.some(([x, y]) => outs.some(o => !over(o, start.x, start.y) && over(o, x, y)))) out.push(`${f.map}: leaves on the way to ${t.kind} ${t.id}`);
      if (over(t, x, y)) continue;
      if (t.kind === 'reward') treasures++; else out.push(`${f.map}: ${t.kind} ${t.id}`);
    }
  }
  return JSON.stringify({ tried, treasures, out });
}
