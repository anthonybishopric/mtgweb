// What a floor looks like: Forge's map, with the tiles of which there is a picture that
// may be used, and simple things of our own where there is none.
import { mix } from './map.js';
import { T } from './way.js';

const LINE = '#14161c', SHADE = '#00000038';

/** Colors of buildings: roof, its light edge, wall, its dark parts. */
const LOOKS = {
  red: ['#6d2a38', '#8a3a47', '#b09a78', '#7c6850'], stone: ['#4b5566', '#6a7689', '#8a93a3', '#5c6575'], blue: ['#24508c', '#3a74bd', '#c3d3e2', '#7f9ab5'],
  dark: ['#2b3140', '#434c60', '#3b4354', '#242936'], tan: ['#8a6f4a', '#a98b60', '#c4a67a', '#8a7252'], orange: ['#a4552a', '#cc7440', '#9c8468', '#6b5a48'],
  jade: ['#0f6b52', '#1b9a78', '#0f7d60', '#0a5542'], bush: ['#1f5c2c', '#4aa052', '#2f7a3d', '#1f5c2c'], green: ['#2c6b3c', '#438f54', '#8f7a5a', '#5f503c'], snow: ['#c3cede', '#e9f0f8', '#8c6a58', '#5f463c'],
  gold: ['#b9791a', '#ffd75e', '#e0a52c', '#a4682a'], dusk: ['#3c3350', '#7a5c9a', '#54466e', '#332b46'], ember: ['#6d2a38', '#c14b45', '#2f2a3c', '#1f1b2a'], white: ['#8fa3b8', '#f4f8fc', '#c3d3e2', '#8fa3b8'], yule: ['#b0303a', '#f0f4f8', '#2f7a3d', '#1f5c2c'],
};

/** How a building is drawn, on w by h units with its middle at the bottom at 0, 0. */
const box = (g, c, x, y, w, h) => { g.fillStyle = c; g.fillRect(x, y, w, h); };
const framed = (g, c, x, y, w, h) => { box(g, LINE, x - 1, y - 1, w + 2, h + 2); box(g, c, x, y, w, h); };
function gate(g, y, w, h) { framed(g, '#3a2a22', -w / 2, y - h, w, h); box(g, '#55402f', -w / 2, y - h, w, 1); }
function gable(g, [roof, edge], top, rows, half) { // a roof seen from the front, as wide as it is high and then some
  for (let i = 0; i < rows; i++) {
    const w = Math.round(1 + (half - 1) * (i + 1) / rows);
    box(g, LINE, -w - 1, top + i, 2 * w + 2, 1); box(g, i % 4 === 3 ? edge : roof, -w, top + i, 2 * w, 1);
  }
  box(g, LINE, -1, top - 1, 2, 1);
}
const at = (g, by) => ({ set fillStyle(c) { g.fillStyle = c; }, fillRect: (x, y, w, h) => g.fillRect(x + by, y, w, h) }); // a brush for boxes that is moved sideways
const DRAW = {
  house(g, l, w, h) {
    const half = w / 2 - 2, wall = Math.round(h * 0.45);
    box(g, SHADE, -half, 0, w - 2, 1);
    framed(g, l[2], -half + 1, -wall - 1, 2 * half - 2, wall); box(g, l[3], -half + 1, -3, 2 * half - 2, 2);
    gable(g, l, -h + 1, h - wall - 1, half);
    if (w > 16) for (const x of [-half + 3, half - 7]) { framed(g, '#e7c36a', x, -wall + 3, 4, 4); box(g, LINE, x + 2, -wall + 3, 1, 4); }
    gate(g, -1, w > 16 ? 8 : 4, w > 16 ? 9 : 6);
  },
  hall(g, l, w, h) { // with a tower on either side
    const half = w / 2 - 2;
    box(g, SHADE, -half, 0, w - 2, 1);
    framed(g, l[2], -half + 4, -h * 0.5, 2 * half - 8, h * 0.5 - 1);
    gable(g, l, -h + 2, h * 0.5 - 2, half - 4);
    for (const x of [-half, half - 7]) { framed(g, l[2], x, -h * 0.62, 7, h * 0.62 - 1); framed(g, l[0], x, -h * 0.62 - 4, 7, 4); box(g, l[1], x, -h * 0.62 - 4, 7, 1); box(g, LINE, x + 3, -h * 0.45, 2, 4); }
    gate(g, -1, 8, 10);
  },
  keep(g, l, w, h) { // with battlements
    const half = w / 2 - 2;
    box(g, SHADE, -half, 0, w - 2, 1);
    framed(g, l[2], -half + 3, -h * 0.6, 2 * half - 6, h * 0.6 - 1);
    for (const [x, t] of [[-half, 0.85], [half - 7, 0.85], [-4, 1]]) {
      const y = Math.round(-h * t) + 3, b = x === -4 ? 8 : 7;
      framed(g, l[2], x, y, b, -y - 1);
      for (let i = 0; i < b; i += 3) { box(g, LINE, x + i - 1, y - 3, 4, 3); box(g, l[1], x + i, y - 2, 2, 2); }
      box(g, '#e7a33c', x + b / 2 - 1, y + 4, 2, 4);
    }
    for (let y = -6; y > -h * 0.55; y -= 5) box(g, l[3], -half + 4, y, 2 * half - 8, 1);
    gate(g, -1, 8, 10);
  },
  dome(g, l, w, h) {
    const half = w / 2 - 2, wall = Math.round(h * 0.4);
    box(g, SHADE, -half, 0, w - 2, 1);
    framed(g, l[2], -half + 1, -wall, 2 * half - 2, wall - 1); box(g, l[3], -half + 1, -3, 2 * half - 2, 2);
    g.fillStyle = LINE; g.beginPath(); g.ellipse(0, -wall, half + 1, h - wall - 3, 0, Math.PI, 0); g.fill();
    g.fillStyle = l[0]; g.beginPath(); g.ellipse(0, -wall - 1, half, h - wall - 5, 0, Math.PI, 0); g.fill();
    g.fillStyle = l[1]; g.beginPath(); g.ellipse(-half * 0.3, -wall - 2, half * 0.45, (h - wall) * 0.6, 0, Math.PI, 0); g.fill();
    framed(g, l[1], -1, -h + 1, 2, 4);
    gate(g, -1, w > 16 ? 8 : 4, w > 16 ? 9 : 6);
  },
  cave(g, l, w, h) {
    g.fillStyle = LINE; g.beginPath(); g.ellipse(0, -1, w / 2 - 1, h - 3, 0, Math.PI, 0); g.fill();
    g.fillStyle = l[2]; g.beginPath(); g.ellipse(0, -1, w / 2 - 2, h - 4, 0, Math.PI, 0); g.fill();
    g.fillStyle = l[1]; g.beginPath(); g.ellipse(-w * 0.16, -h * 0.45, w * 0.18, h * 0.24, 0, 0, 7); g.fill();
    g.fillStyle = '#0b0d12'; g.beginPath(); g.ellipse(0, -1, w * 0.2, h * 0.42, 0, Math.PI, 0); g.fill();
  },
  tower(g, l, w, h) {
    box(g, SHADE, -5, 0, 12, 1);
    framed(g, l[2], -4, -h + 10, 8, h - 11);
    for (let y = -6; y > -h + 12; y -= 6) box(g, l[3], -4, y, 8, 2);
    gable(g, l, -h + 2, 8, 6);
    framed(g, '#ffd75e', -2, -h + 13, 4, 3); gate(g, -1, 4, 6);
  },
  tent(g, l) {
    box(g, SHADE, -6, 0, 14, 1); gable(g, l, -13, 13, 6);
    for (let i = 0; i < 7; i++) box(g, LINE, -1 - Math.floor(i / 3), -7 + i, 2 + 2 * Math.floor(i / 3), 1);
  },
  hut(g, l) {
    box(g, SHADE, -5, 0, 12, 1); framed(g, l[2], -5, -7, 10, 6); box(g, l[3], -5, -2, 10, 1);
    gable(g, l, -14, 7, 7); gate(g, -1, 4, 5);
  },
  stone(g, l) { box(g, SHADE, -4, 0, 10, 1); framed(g, l[2], -3, -10, 6, 9); box(g, l[1], -3, -10, 6, 1); box(g, l[3], -1, -7, 2, 3); framed(g, l[3], -5, -3, 10, 2); },
  statue(g, l) { box(g, SHADE, -5, 0, 12, 1); framed(g, l[3], -5, -4, 10, 3); framed(g, l[2], -2, -11, 4, 7); framed(g, l[1], -1, -14, 3, 3); },
  wall(g, l) { box(g, l[2], -8, -16, 16, 16); box(g, l[1], -8, -16, 16, 2); for (let y = -11; y < 0; y += 5) box(g, l[3], -8, y, 16, 1); for (let i = 0; i < 6; i++) box(g, l[3], -6 + i % 3 * 5 + (i > 2 ? 2 : 0), -14 + (i > 2 ? 4 : 0), 1, 4); },
  fire(g) { box(g, '#6b4a32', -5, -3, 10, 2); gable(g, ['#e4572e', '#ffd75e'], -11, 9, 4); box(g, '#ffd75e', -1, -6, 2, 4); },
  tree(g) { framed(g, '#6b4a32', -1, -6, 3, 5); g.fillStyle = LINE; g.beginPath(); g.ellipse(0, -9, 7, 6.5, 0, 0, 7); g.fill(); g.fillStyle = '#2f7a3d'; g.beginPath(); g.ellipse(0, -9, 6, 5.5, 0, 0, 7); g.fill(); g.fillStyle = '#4aa052'; g.beginPath(); g.ellipse(-2, -11, 3, 2.5, 0, 0, 7); g.fill(); },
  dock(g, l, w, h) { framed(g, '#5b4335', -w / 2 + 1, -h + 2, w - 2, h - 4); for (let y = -h + 6; y < -2; y += 5) box(g, '#3c2b22', -w / 2 + 1, y, w - 2, 1); framed(g, '#8a5a34', -w / 2 + 5, -h + 7, 9, 9); box(g, '#b98a52', -w / 2 + 5, -h + 7, 9, 2); g.fillStyle = LINE; g.beginPath(); g.ellipse(w / 2 - 9, -9, 6, 4.5, 0, 0, 7); g.fill(); g.fillStyle = '#a4552a'; g.beginPath(); g.ellipse(w / 2 - 9, -9, 5, 3.5, 0, 0, 7); g.fill(); },
  pool(g) { g.fillStyle = LINE; g.beginPath(); g.ellipse(0, -7, 7.5, 5.5, 0, 0, 7); g.fill(); g.fillStyle = '#4aa8e0'; g.beginPath(); g.ellipse(0, -7, 6.5, 4.5, 0, 0, 7); g.fill(); },
  plants(g, l, w) { // mushrooms
    for (const [x, y, r] of [[-w / 4, -12, 6], [w / 4 - 1, -9, 5], [0, -6, 3.5]]) {
      framed(g, '#d9c7a4', x - 1, y, 2, -y - 1);
      for (const [c, q] of [[LINE, r + 1], ['#c14b45', r]]) { g.fillStyle = c; g.beginPath(); g.ellipse(x, y + 1, q, q * 0.8, 0, Math.PI, 0); g.fill(); }
      box(g, '#f0d9c8', x - 2, y - 2, 1, 1); box(g, '#f0d9c8', x + 1, y - 1, 1, 1);
    }
  },
  grove(g, l, w, h) { // a cave under trees
    DRAW.cave(g, LOOKS.stone, w * 0.6, h * 0.55);
    for (const [x, y] of [[-10, -12], [10, -12], [-4, -16], [5, -17], [-11, 0], [11, 0]]) { g.save(); g.translate(x, y); DRAW.tree(g); g.restore(); }
  },
  palm(g) {
    box(g, SHADE, -4, 0, 9, 1); framed(g, '#7a5636', -1, -8, 2, 7);
    for (const [x, y, w] of [[-7, -9, 5], [-5, -12, 10], [2, -9, 5], [-3, -14, 6]]) box(g, LINE, x - 1, y - 1, w + 2, 4);
    for (const [x, y, w] of [[-7, -9, 5], [-5, -12, 10], [2, -9, 5], [-3, -14, 6]]) { box(g, '#2f7a3d', x, y, w, 2); box(g, '#4aa052', x, y, w - 1, 1); }
  },
  bare(g) { // a tree without leaves
    box(g, SHADE, -4, 0, 9, 1);
    for (const [x, y, w, h] of [[-1, -10, 3, 9], [-5, -9, 2, 4], [-5, -6, 5, 2], [3, -12, 2, 5], [1, -8, 4, 2], [-2, -14, 2, 5]]) box(g, LINE, x - 1, y - 1, w + 2, h + 2);
    for (const [x, y, w, h] of [[-1, -10, 3, 9], [-5, -9, 2, 4], [-5, -6, 5, 2], [3, -12, 2, 5], [1, -8, 4, 2], [-2, -14, 2, 5]]) box(g, '#6b5146', x, y, w, h);
  },
  mound(g, l) {
    g.fillStyle = LINE; g.beginPath(); g.ellipse(0, -2, 7, 8, 0, Math.PI, 0); g.fill();
    g.fillStyle = l[2]; g.beginPath(); g.ellipse(0, -3, 6, 6, 0, Math.PI, 0); g.fill();
    g.fillStyle = l[1]; g.beginPath(); g.ellipse(-2, -5, 2.5, 2, 0, 0, 7); g.fill();
  },
  plinth(g, l) { // the foot of a pillar that goes on above
    box(g, SHADE, -7, 0, 15, 1); framed(g, l[2], -5, -16, 10, 12); box(g, l[1], -5, -16, 2, 12); box(g, l[3], 3, -16, 2, 12); framed(g, '#6a7285', -7, -5, 14, 4); box(g, '#959eb0', -7, -5, 14, 1);
  },
  heap(g, l, w, h) { // of stones, wood or gold
    box(g, SHADE, -w / 2 + 1, 0, w - 2, 1);
    for (const [x, y, r] of [[0, 0.62, 0.2], [-0.2, 0.4, 0.2], [0.2, 0.38, 0.21], [-0.3, 0.18, 0.17], [0.02, 0.18, 0.2], [0.31, 0.17, 0.16]]) for (const [c, q, up] of [[LINE, 1, 0], [l[3], 0, 0], [l[2], -1, 1], [l[1], -r * w * 0.6, r * w * 0.35]]) {
      if (r * w + q > 0) { g.fillStyle = c; g.beginPath(); g.ellipse(x * w - up / 2, -y * h * 0.9 - up, r * w + q, r * h * 0.85 + q, 0, 0, 7); g.fill(); }
    }
  },
  crystal(g, l, w, h) {
    box(g, SHADE, -w / 2 + 2, 0, w - 4, 1);
    for (const [x, t, b] of [[-0.24, 0.55, 0.13], [0.25, 0.62, 0.13], [0, 0.95, 0.17]]) for (const [c, q] of [[LINE, 1], [l[2], 0], [l[1], -b * w * 0.55]]) {
      const r = b * w + q, m = x * w - (q < 0 ? b * w * 0.35 : 0);
      g.fillStyle = c; g.beginPath(); g.moveTo(m, -t * h - q); g.lineTo(m + r, -t * h * 0.65); g.lineTo(m + r * 0.7, q > 0 ? 0 : -1); g.lineTo(m - r * 0.7, q > 0 ? 0 : -1); g.lineTo(m - r, -t * h * 0.65); g.fill();
    }
  },
  ruin(g, l, w, h) { // walls that fell down
    box(g, SHADE, -w / 2 + 1, 0, w - 2, 1);
    for (const [x, t, b] of [[-0.46, 0.9, 0.2], [-0.24, 0.5, 0.14], [0.08, 0.4, 0.16], [0.26, 0.8, 0.2]]) { const W = Math.round(w * b), H = Math.round(h * t) - 2, X = Math.round(w * x); framed(g, l[2], X, -H, W, H - 1); box(g, l[1], X, -H, W, 1); for (let y = -4; y > -H + 2; y -= 5) box(g, l[3], X, y, W, 1); }
    framed(g, l[3], Math.round(-w * 0.1), -4, 5, 3);
  },
  works(g, l, w, h) { // a scaffold with a hoist, over a furnace
    box(g, SHADE, -w / 2 + 1, 0, w - 2, 1);
    const a = Math.round(-w * 0.4), b = Math.round(w * 0.1), W = Math.round(w * 0.32);
    framed(g, l[2], b, -Math.round(h * 0.8), W, Math.round(h * 0.8) - 1); gable(at(g, b + W / 2), l, -h + 2, Math.round(h * 0.2), Math.round(W / 2) + 1);
    box(g, LINE, b + 2, -Math.round(h * 0.6), W - 4, 5); for (let y = -4; y > -h * 0.4; y -= 4) box(g, l[3], b, y, W, 1);
    framed(g, l[0], a, -Math.round(h * 0.72), b - a, 2); box(g, LINE, a + 2, -Math.round(h * 0.7), 1, Math.round(h * 0.25));
    framed(g, '#4b5566', a, -Math.round(h * 0.36), Math.round(w * 0.38), Math.round(h * 0.36) - 1); box(g, '#e4572e', a + 2, -5, Math.round(w * 0.38) - 4, 4); box(g, '#ffd75e', a + 3, -3, Math.round(w * 0.38) - 6, 2);
  },
  cart(g, l) { box(g, SHADE, -6, 0, 13, 1); framed(g, l[3], -6, -8, 12, 5); box(g, l[2], -6, -8, 12, 1); for (const [x, y] of [[-5, -10], [-2, -11], [1, -10]]) framed(g, l[1], x, y, 3, 2); for (const x of [-4, 3]) { framed(g, '#4b5566', x - 1, -4, 3, 3); } },
  crate(g, l) { box(g, SHADE, -5, 0, 12, 1); framed(g, l[2], -5, -10, 10, 9); box(g, l[1], -5, -10, 10, 2); box(g, l[3], -5, -5, 10, 1); box(g, l[3], -1, -8, 2, 7); },
  pot(g, l) { box(g, SHADE, -5, 0, 12, 1); for (const [c, q] of [[LINE, 1], [l[2], 0]]) { g.fillStyle = c; g.beginPath(); g.ellipse(0, -5, 5 + q, 4 + q, 0, 0, 7); g.fill(); } framed(g, l[3], -3, -10, 6, 2); box(g, l[1], -3, -7, 2, 2); },
  lamp(g, l) { box(g, SHADE, -2, 0, 6, 1); framed(g, l[3], -1, -9, 2, 8); framed(g, l[1], -2, -13, 4, 4); box(g, l[0], -2, -10, 4, 1); },
  litter(g, l) { for (const [x, y, w] of [[-6, -4, 5], [1, -3, 5], [-2, -9, 4]]) { box(g, LINE, x - 1, y - 1, w + 2, 4); box(g, l[2], x, y, w, 2); box(g, l[1], x, y, w - 1, 1); } },
  bench(g, l) { box(g, SHADE, -7, 0, 15, 1); framed(g, l[2], -7, -9, 14, 3); box(g, l[1], -7, -9, 14, 1); framed(g, l[3], -6, -5, 2, 4); framed(g, l[3], 4, -5, 2, 4); framed(g, l[2], -7, -5, 14, 1); },
  grate(g, l) { framed(g, l[3], -6, -14, 12, 12); for (let i = -4; i < 6; i += 3) { box(g, LINE, i - 1, -14, 2, 12); box(g, LINE, -6, i - 9, 12, 1); } box(g, l[1], -6, -14, 12, 1); },
  notice(g, l) { box(g, SHADE, -5, 0, 12, 1); framed(g, l[3], -1, -5, 2, 4); framed(g, l[2], -6, -13, 12, 8); box(g, l[1], -6, -13, 12, 1); box(g, LINE, -4, -10, 8, 1); box(g, LINE, -4, -8, 6, 1); },
  snowman(g) { box(g, SHADE, -5, 0, 12, 1); for (const [y, r] of [[-5, 4.5], [-11, 3]]) for (const [c, q] of [[LINE, 1], ['#e9f0f8', 0]]) { g.fillStyle = c; g.beginPath(); g.ellipse(0, y, r + q, r + q, 0, 0, 7); g.fill(); } box(g, LINE, -2, -12, 1, 1); box(g, LINE, 1, -12, 1, 1); box(g, '#cc7440', 0, -11, 2, 1); box(g, '#b0303a', -3, -8, 6, 1); },
  fir(g, l, w, h) { // with lights
    box(g, SHADE, -w * 0.3, 0, w * 0.6, 1); framed(g, '#6b4a32', -2, -5, 4, 4);
    for (const [t, r] of [[0.2, 0.42], [0.42, 0.33], [0.62, 0.22]]) gable(g, ['#1f5c2c', '#4aa052'], -Math.round(h * (t + 0.3)), Math.round(h * 0.3), Math.round(w * r));
    for (const [x, y, c] of [[-8, -9, 0], [2, -8, 1], [9, -9, 0], [-4, -16, 1], [5, -15, 0], [0, -22, 1]]) box(g, c ? '#ffd75e' : '#e4572e', x, y, 2, 2);
    box(g, '#ffd75e', -1, -h + 1, 3, 3);
  },
  gaunt(g) { // a large tree without leaves
    box(g, SHADE, -8, 0, 17, 1);
    for (const [c, q] of [[LINE, 2], ['#4a3a34', 0]]) { g.strokeStyle = c; for (const [b, ...l] of [[5, 0, -1, 0, -14], [3, 0, -13, -8, -20], [3, 0, -12, 8, -19], [2, -8, -19, -13, -18], [2, -7, -20, -8, -28], [2, 7, -19, 13, -22], [2, 6, -18, 7, -27], [2, 0, -14, 0, -26]]) { g.lineWidth = b + q; g.lineCap = 'butt'; g.beginPath(); g.moveTo(l[0], l[1]); g.lineTo(l[2], l[3]); g.stroke(); } }
  },
  pit(g, l, w, h) { for (const [c, q] of [[LINE, 0], [l[1], -1], [l[3], -2], ['#07080c', -4]]) { g.fillStyle = c; g.beginPath(); g.ellipse(0, -h / 2, w / 2 - 1 + q, h / 2 - 1 + q, 0, 0, 7); g.fill(); } },
  circle(g, l, w, h) { // drawn on the ground
    g.strokeStyle = l[1]; g.lineWidth = 1.5; g.beginPath(); g.ellipse(0, -h / 2, w / 2 - 2, h / 2 - 3, 0, 0, 7); g.stroke();
    g.beginPath(); for (let i = 0; i < 6; i++) { const a = i * 4 * Math.PI / 5 + Math.PI / 2; g.lineTo(Math.cos(a) * (w / 2 - 2), Math.sin(a) * (h / 2 - 3) - h / 2); } g.stroke();
  },
  crab(g, l) { for (const x of [-1, 1]) { for (const [a, b] of [[9, -16], [11, -9], [9, -3]]) { g.strokeStyle = LINE; g.lineWidth = 4; g.beginPath(); g.moveTo(0, -9); g.lineTo(x * (a + 3), b); g.stroke(); g.strokeStyle = l[0]; g.lineWidth = 2; g.stroke(); } } for (const [c, q] of [[LINE, 1], [l[1], 0]]) { g.fillStyle = c; g.beginPath(); g.ellipse(0, -9, 9 + q, 6 + q, 0, 0, 7); g.fill(); } box(g, l[0], -4, -12, 3, 2); box(g, l[0], 2, -9, 3, 2); },
  camp(g) { // a fire among trees
    for (const [x, y] of [[-10, -11], [10, -11], [0, -17]]) { g.save(); g.translate(x, y); DRAW.tree(g); g.restore(); }
    DRAW.stone(at(g, -11), LOOKS.red); DRAW.stone(at(g, 11), LOOKS.red); DRAW.fire(g);
  },
  slab(g, l, w, h, rgb) { const c = f => `rgb(${rgb.map(v => Math.min(255, v * f)).join(' ')})`; box(g, c(1), -8, -16, 16, 16); for (let y = -13; y < 0; y += 5) box(g, c(0.75), -8, y, 16, 1); box(g, c(1.25), -8, -16, 16, 1); },
  lava(g) { box(g, '#e4572e', -8, -16, 16, 16); for (const [x, y] of [[-6, -14], [2, -12], [-3, -7], [4, -4], [-7, -2]]) box(g, '#ffd75e', x, y, 4, 2); },
  post(g, l) { box(g, SHADE, -2, 0, 6, 1); framed(g, l[2], -1, -9, 3, 9); box(g, l[1], -1, -9, 3, 1); },
};

/** A hedge, a fence or a wall, from the middle of a tile to those of its sides that are in arms. */
const FENCES = { hedge: ['#1f5c2c', '#3c8f45', 7], wood: ['#8a5a34', '#b98a52', 4], stone: ['#6a7285', '#959eb0', 5] };
function fence(g, [dark, light, t], arms) {
  const a = -Math.floor(t / 2), to = { N: [a, -8, t, 8 + a + t], S: [a, a, t, 8 - a], W: [-8, a, 8 + a + t, t], E: [a, a, 8 - a, t] }, l = [...arms].map(x => [x, to[x]]);
  for (const [k, [x, y, w, h]] of l) k === 'N' || k === 'S' ? box(g, LINE, x - 1, y, w + 2, h) : box(g, LINE, x, y - 1, w, h + 2);
  for (const [, r] of l) box(g, dark, ...r);
  for (const [k, [x, y, w, h]] of l) k === 'N' || k === 'S' ? box(g, light, x + 1, y, 1, h) : box(g, light, x, y, w, 1);
}
// The wing beside the door of a small shop, whose other half has a picture.
const WING = {
  1175: g => { box(g, LINE, -8, -8, 13, 8); box(g, '#6d2a38', -8, -7, 12, 7); box(g, '#8a3a47', -8, -7, 12, 1); box(g, '#4f1e2a', -6, -4, 4, 1); box(g, '#4f1e2a', 0, -4, 3, 1); },
  1203: g => { box(g, LINE, -8, -16, 14, 11); box(g, '#5b4a42', -8, -16, 12, 9); box(g, '#76625a', -8, -9, 12, 2); box(g, SHADE, -7, -5, 14, 1); },
};

// Buildings on Forge's buildings.png, by their first tile: what we have instead, and how large it is in tiles.
const ROW = 28, BUILDINGS = new Map();
for (const [shape, look, w, h, ...l] of [
  ['house', 'red', 1, 2, 1109], ['house', 'red', 2, 2, 1112, 1114, 1110, 22], ['house', 'snow', 1, 2, 1057], ['house', 'snow', 2, 2, 1058, 796, 852],
  ['hall', 'red', 2, 2, 670, 666, 24], ['hall', 'stone', 2, 2, 598, 658], ['hall', 'blue', 2, 2, 782, 774], ['hall', 'tan', 2, 2, 428],
  ['keep', 'dark', 2, 2, 602, 604, 614, 612, 832, 838], ['keep', 'stone', 2, 2, 422, 664, 828], ['keep', 'ember', 3, 3, 15], ['dome', 'blue', 2, 2, 776, 20], ['dome', 'orange', 2, 2, 778, 656], ['dome', 'tan', 2, 2, 536],
  ['dome', 'stone', 2, 2, 486], ['dome', 'dusk', 2, 2, 484], ['dome', 'ember', 2, 2, 558], ['dome', 'jade', 4, 4, 1044], ['tower', 'orange', 1, 2, 327, 329], ['tower', 'blue', 1, 2, 268], ['tower', 'red', 1, 2, 322], ['tower', 'white', 1, 2, 328],
  ['cave', 'tan', 2, 2, 488], ['cave', 'bush', 2, 2, 1248], ['cave', 'gold', 2, 2, 194], ['grove', '', 2, 2, 884, 890, 892, 1192, 1200], ['camp', '', 2, 2, 886], ['cave', 'stone', 2, 2, 312, 82], ['dock', 'tan', 2, 2, 648, 644, 646, 650],
  ['ruin', 'stone', 2, 2, 478], ['ruin', 'dark', 3, 2, 191], ['heap', 'stone', 2, 2, 652], ['heap', 'gold', 2, 2, 318], ['heap', 'dark', 2, 2, 826], ['crystal', 'gold', 2, 2, 208], ['crystal', 'white', 2, 2, 88], ['crystal', 'jade', 1, 1, 101],
  ['works', 'orange', 2, 2, 80, 134, 136, 138, 206, 252, 254, 258, 260, 262, 264], ['works', 'stone', 1, 2, 314], ['fir', '', 2, 2, 1055], ['gaunt', '', 2, 2, 482], ['pit', 'dark', 2, 1, 378], ['circle', 'red', 2, 2, 610], ['crab', 'orange', 2, 2, 720],
  ['hut', 'orange', 1, 1, 997, 998, 464], ['hut', 'tan', 1, 1, 909], ['hut', 'stone', 1, 1, 1168, 465], ['hut', 'snow', 1, 1, 1078, 1079, 1080, 1081], ['hut', 'yule', 1, 1, 1020, 1021, 1022, 1054], ['mound', 'white', 1, 1, 1082], ['house', 'red', 1, 1, 942, 943, 944, 945, 946],
  ['tent', 'blue', 1, 1, 475], ['tent', 'green', 1, 1, 472], ['tent', 'stone', 1, 1, 468], ['tent', 'tan', 1, 1, 473, 386, 1169], ['tent', 'red', 1, 1, 174], ['stone', 'stone', 1, 1, 712, 713, 740, 741], ['statue', 'stone', 1, 1, 495, 518], ['statue', 'tan', 1, 1, 520, 1172],
  ['plinth', 'tan', 1, 1, 358], ['plinth', 'green', 1, 1, 359], ['plinth', 'blue', 1, 1, 360], ['plinth', 'dusk', 1, 1, 361], ['plinth', 'stone', 1, 1, 362], ['plinth', 'dark', 1, 1, 363],
  ['wall', 'stone', 1, 1, 210, 212], ['wall', 'jade', 1, 1, 745, 1008, 1011, 725, 753], ['wall', 'dark', 1, 1, 1358, 1331],
  ['fire', '', 1, 1, 523, 1166, 175], ['tree', '', 1, 1, 354, 113], ['pool', '', 1, 1, 453], ['plants', '', 2, 1, 284, 380], ['lava', '', 1, 1, 13, 41], ['grate', 'dark', 1, 1, 551, 606, 607, 634], ['lamp', 'gold', 1, 1, 1048, 1049, 1050], ['lamp', 'red', 1, 1, 461],
  ['heap', 'orange', 1, 1, 403, 496, 500], ['heap', 'gold', 1, 1, 497], ['heap', 'dark', 1, 1, 498], ['heap', 'blue', 1, 1, 501], ['heap', 'red', 1, 1, 373, 502], ['pot', 'tan', 1, 1, 490, 526], ['pot', 'dark', 1, 1, 499, 1052], ['pot', 'orange', 1, 1, 527, 1171],
  ['cart', 'tan', 1, 1, 401], ['cart', 'red', 1, 1, 1077], ['crate', 'tan', 1, 1, 145], ['crate', 'stone', 1, 1, 173], ['bench', 'orange', 1, 1, 936, 937], ['snowman', '', 1, 1, 992, 993, 994],
  ['litter', 'tan', 1, 1, 189, 190, 216, 217, 218, 1053, 1167], ['litter', 'stone', 1, 1, 525, 635, 966], ['notice', 'tan', 1, 1, 1280, 1364, 1394, 1508, 1564, 1586, 1589], ['slab', '', 1, 1, 757, 767, 1160, 1161], ['post', 'stone', 1, 1, 238, 240],
]) for (const n of l) for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) BUILDINGS.set(n + y * ROW + x, { shape, look: LOOKS[look], w, h, x, y });

// Parts of buildings without a picture that look like another part that has one, seen in a mirror.
const MIRRORED = { 18: 19, 115: 114, 121: 120, 123: 122, 125: 124, 296: 294, 339: 338, 405: 404, 455: 454, 505: 504, 563: 562, 567: 566, 569: 568, 621: 620, 747: 746, 751: 750, 755: 754 };

// Small things on Forge's main.png, in the same way. Some litter is left out.
const DECOR = new Map(), thing = (f, ...l) => { for (const n of l) for (let i = [n].flat()[0]; i <= [n].flat().at(-1); i++) DECOR.set(i, f); };
const drawn = (shape, look) => g => { g.translate(0, T / 2 - 1); DRAW[shape](g, LOOKS[look]); };
thing(null, [3, 7], [34, 38], [40, 44], [51, 56], 60, 61, 71, [144, 148], 154, [160, 163], 165, 167, 170, [192, 195], [197, 202], [210, 214], 218, 219, 227, 228, 234, 244, 302, 304, 305, 308, 2254, 2411, 2570, 2572, 3204, [3223, 3225], 3362, 3364, 3382, 3414, [3443, 3445], 3451, 3453, 3572);
thing(g => { box(g, '#1f5c2c', -8, -8, 16, 16); drawn('tree')(g); }, 3114, 3273);
thing(drawn('mound', 'bush'), 39, 196, 3447, 3448);
thing(drawn('mound', 'tan'), 164, 306);
thing(drawn('stone', 'stone'), 929, 1087, 3454);
thing(drawn('hut', 'stone'), 295);
thing(drawn('palm'), 2003, 2004, [2160, 2162], [2318, 2320], 2668, 3910, 4384, 4385, 4387, 4543, 4545, 4701, 4703);
thing(drawn('bare'), 208, 2194, 2195, 3307, 3309, 3458, 3459, [3463, 3467], [3622, 3625], 4398, 4400, [4554, 4558], [4712, 4716], 5347, 5348, [5502, 5506], [5660, 5664]);
for (const [kind, arms] of [['hedge', { 413: 'E', 414: 'EW', 415: 'W', 571: 'ES', 573: 'WS', 728: 'NS', 887: 'NE', 889: 'NW' }], ['wood', { 418: 'EW', 575: 'ES', 577: 'WS', 732: 'NS', 891: 'NE', 893: 'NW', 1046: 'EW', 1203: 'ES', 1205: 'WS', 1360: 'NS', 1519: 'NE', 1521: 'NW' }],
  ['stone', { 1050: 'EW', 1207: 'ES', 1209: 'WS', 1364: 'NS', 1523: 'NE', 1525: 'NW' }]]) for (const n in arms) thing(g => fence(g, FENCES[kind], arms[n]), +n);
// The edges of parapets and of walls seen from above, along one side of a tile.
const edge = (...r) => (g, k) => { const c = k.rgb.map(v => Math.min(255, v * 1.5)); box(g, LINE, ...r); g.fillStyle = `rgb(${c.join(' ')})`; g.fillRect(r[0] + (r[2] < 16), r[1] + (r[2] === 16), r[2] === 16 ? 16 : r[2] - 2, r[2] === 16 ? r[3] - 2 : 16); };
thing(edge(-8, 4, 16, 4), 3477, 3482, 3492, 3951, 3956);
thing(edge(4, -8, 4, 16), 3098, 3634, 3639, 3649, 4113);
thing(edge(-8, -8, 4, 16), 3100, 3636, 3641, 3651, 4115);
thing(edge(-8, -8, 16, 8), 3796, 3811, 3966, 4123, 4125, 4270, 4275);
thing(null, 2214, 2216, 3476, 3478, 3481, 3483, 3491, 3493, 3792, 3794, 3797, 3799, 3807, 3809, 3950, 3952, 3955, 3957, 4266, 4268, 4271, 4273);
const planks = (x, y, w, h) => g => { box(g, '#5b3437', -8, -8, 16, 16); for (let i = -8; i < 8; i += 4) box(g, '#3f2327', x * i - 8 * y, y * i - 8 * x, w, h); };
thing(planks(0, 1, 16, 1), [5968, 5970], 6128, [6284, 6286]);
thing(planks(1, 0, 1, 16), [5971, 5973], [6129, 6131], [6287, 6289]);

/** Tiles that are signs in Forge, and where a sign of ours goes: what it is for, and its place from the corner of the tile. */
const BOARDS = { 'main.png2349': ['inn', 8, 8], 'buildings.png1371': ['quest', 8, 8], 'buildings.png1286': ['arena', 16, 8], 'buildings.png1287': [], 'buildings.png1314': ['spellsmith', 16, 8], 'buildings.png1315': [], 'buildings.png1390': ['spellsmith', 8, 8], 'buildings.png491': [] };

// Paths on Forge's main.png: 16 pieces in 4 rows, by the first of them. Each leads to those of its sides that are named.
const SHEET = 158, PATHS = [1073, 1077, 1680, 2308], PIECES = ['', 'E', 'EW', 'W', 'S', 'SE', 'SEW', 'SW', 'NS', 'NSE', 'NSEW', 'NSW', 'N', 'NE', 'NEW', 'NW'];

/** A piece of a path without a picture, put together from quarters of pieces of the same path that have one, so that they
    join without a seam. Returns the quarters from the upper left to the lower right, each as where it is on the picture of
    the tiles and whether it is mirrored from left to right and from top to bottom; or undefined. */
export function joined(n, at) {
  const first = PATHS.find(f => n >= f && (n - f) % SHEET < 4 && n - f < 4 * SHEET);
  if (first === undefined) return;
  const sides = PIECES[Math.floor((n - first) / SHEET) * 4 + (n - first) % SHEET], turned = (p, h, v) => [...p].map(d => h && { E: 'W', W: 'E' }[d] || v && { N: 'S', S: 'N' }[d] || d);
  const have = PIECES.flatMap((p, i) => { const from = p && at(first + Math.floor(i / 4) * SHEET + i % 4); return from ? [0, 1, 2, 3].map(m => ({ p: turned(p, m & 1, m & 2), from, h: m & 1, v: m >> 1 })) : []; });
  // What does for a quarter: a piece that is the same on both sides that the quarter touches. Better one that isn't mirrored, and one that does for more quarters.
  const same = (x, q) => [...q].every(d => x.p.includes(d) === sides.includes(d)), quarters = ['NW', 'NE', 'SW', 'SE'], worth = x => quarters.filter(q => same(x, q)).length - 5 * (x.h + x.v);
  const out = sides && quarters.map((q, i) => { const x = have.filter(x => same(x, q)).sort((a, b) => worth(b) - worth(a))[0]; return x && [x.from[0] + (i % 2 ^ x.h) * T / 2, x.from[1] + (i >> 1 ^ x.v) * T / 2, x.h, x.v]; });
  return out && out.every(Boolean) ? out : undefined;
}

/** Draws the floor s. solid is where its walls are, art where tiles are on the picture of them.
    plain are the parts of buildings of which there is nothing but a color. */
export function paint(s, art, solid) {
  const pw = s.w * T, ph = s.h * T, picture = Object.assign(document.createElement('canvas'), { width: pw, height: ph }), g = picture.getContext('2d');
  const small = Object.assign(document.createElement('canvas'), { width: s.w, height: s.h }), l = small.getContext('2d'), d = l.createImageData(s.w, s.h);
  g.fillStyle = '#0b0d12'; g.fillRect(0, 0, pw, ph);
  const kinds = (s.tiles || []).map(([name, n, r, gr, b, a]) => {
    const at = art.at(name, n), mine = !at;
    return { n, at, rgb: [r, gr, b], a, building: name === 'buildings.png', other: mine && name === 'buildings.png' && MIRRORED[n] && art.at(name, MIRRORED[n]), joined: mine && name === 'main.png' && joined(n, i => art.at(name, i)), sign: BOARDS[name + n], decor: mine && name === 'main.png' && DECOR.has(n), wing: mine && art.image && name === 'buildings.png' && WING[n], part: name === 'buildings.png' && BUILDINGS.get(n) };
  });
  const layers = (s.layers || []).map(l => { const b = Uint8Array.from(atob(l), x => x.charCodeAt(0)); return Array.from({ length: s.w * s.h }, (_, i) => b[2 * i] | b[2 * i + 1] << 8); });
  // Where a building stands, and which it is: the place of its first tile, which is on the other side if it is mirrored.
  const where = (k, i, v) => `${i + (v & 0x8000 ? k.part.x : -k.part.x) - k.part.y * s.w} ${k.n - k.part.x - k.part.y * ROW} ${v & 0x8000}`;
  // Buildings that lack a picture, or a part of one, are drawn whole by us.
  const ours = new Set(), signs = [], wings = new Set(), plain = [];
  for (const layer of layers) layer.forEach((v, i) => { const k = kinds[(v & 0x1fff) - 1]; if (k?.part && !k.at && !k.other) ours.add(where(k, i, v)); });
  const bare = new Uint8Array(s.w * s.h).fill(1), built = new Uint8Array(s.w * s.h); // where walls are not to be seen in a picture, and where buildings are
  for (const layer of layers) {
    for (let i = 0; i < s.w * s.h; i++) {
      const v = layer[i], k = kinds[(v & 0x1fff) - 1], x = i % s.w, y = Math.floor(i / s.w);
      if (!k) continue;
      if (k.sign) { built[i] = 1; if (k.sign.length) signs.push({ kind: k.sign[0], x: x * T + k.sign[1], y: y * T + k.sign[2] }); continue; }
      if (k.part && ours.has(where(k, i, v))) { // tile by tile, so that what is in front of it stays there
        g.save();
        g.beginPath(); g.rect(x * T, y * T, T, T); g.clip();
        g.translate(x * T + T / 2, (y + k.part.h - k.part.y) * T - 1);
        if (v & 0x8000) g.scale(-1, 1);
        g.translate((k.part.w / 2 - k.part.x - 0.5) * T, 0);
        DRAW[k.part.shape](g, k.part.look, k.part.w * T, k.part.h * T, k.rgb);
        g.restore();
        built[i] = 1;
      } else if (k.at || k.other || k.joined || k.wing || k.decor) {
        const f = k.decor && DECOR.get(k.n);
        if (k.decor && !f) continue;
        g.save();
        g.translate(x * T + T / 2, y * T + T / 2);
        if (v & 0x8000) g.scale(-1, 1);
        if (v & 0x4000) g.scale(1, -1);
        if (v & 0x2000) g.transform(0, 1, 1, 0, 0, 0);
        if (k.at) g.drawImage(art.image, ...k.at, T, T, -T / 2, -T / 2, T, T);
        else if (k.other) { g.scale(-1, 1); g.drawImage(art.image, ...k.other, T, T, -T / 2, -T / 2, T, T); }
        else if (k.joined) k.joined.forEach(([sx, sy, h, v], q) => { g.save(); g.translate((q % 2 - 0.5) * T / 2, ((q >> 1) - 0.5) * T / 2); g.scale(h ? -1 : 1, v ? -1 : 1); g.drawImage(art.image, sx, sy, T / 2, T / 2, -T / 4, -T / 4, T / 2, T / 2); g.restore(); });
        else if (f) { f(g, k); built[i] = 1; }
        else { g.translate(0, T / 2); k.wing(g); if (k.n === 1203) wings.add(i); }
        g.restore();
        bare[i] = 0;
      } else {
        if (k.building) plain.push(k.n);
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
  for (let i = 0; i < bare.length; i++) if (bare[i] && !built[i]) g.rect(i % s.w * T, Math.floor(i / s.w) * T, T, T);
  g.clip();
  g.fillStyle = '#0b0d12a8';
  g.beginPath();
  for (const r of s.walls || []) g.rect(...r.map(v => v / 10));
  g.fill('nonzero');
  // A lighter edge on top of each wall, where there is ground above it.
  g.fillStyle = '#ffffff2e';
  for (const r of s.walls || []) { const [x, y, w] = r.map(v => v / 10); for (let i = 0; i < w; i += 2) if (!solid.wall(x + i, y - 2, 2, 1)) g.fillRect(x + i, y, 2, 1); }
  g.restore();
  l.putImageData(d, 0, 0);
  l.fillStyle = '#0b0d1299';
  l.beginPath();
  for (const r of s.walls || []) l.rect(...r.map(v => v / 10 / T));
  l.fill('nonzero');
  return { picture, small, signs, wings, plain };
}

export const SIGNS = { shop: '🛒', inn: '🛏', spellsmith: '⚒', shardtrader: '💎', arena: '⚔', quest: '!' };

/** Where the sign of each place goes: on the blank wall of a small shop, else where Forge has one, and otherwise above its door.
    Returns spots by the numbers of the places, each with whether the sign hangs on a wall. */
export function posts(floor, things) {
  const out = new Map(), left = [...floor.signs];
  for (const t of things) {
    if (!SIGNS[t.kind]) continue;
    const x = t.x + t.w / 2, y = t.y + t.h / 2, far = s => Math.hypot(s.x - x, s.y - y);
    const cell = Math.floor(y / T) * floor.w + Math.floor(x / T), wall = [cell + 1, cell].find(i => floor.wings.has(i));
    if (wall !== undefined) { out.set(t.id, [wall % floor.w * T + 6, Math.floor(wall / floor.w) * T + 5, true]); continue; }
    const s = left.filter(s => s.kind === t.kind && far(s) < 8 * T).sort((a, b) => far(a) - far(b))[0];
    if (s) left.splice(left.indexOf(s), 1);
    out.set(t.id, s ? [s.x, s.y, false] : t.sign ? [t.sign[0] + 8, t.sign[1] + 8, false] : [x, t.y - 10, false]);
  }
  return out;
}

/** A wooden board, on a post unless it hangs on a wall. */
function plank(c, x, y, hangs, still) {
  if (!hangs) { box(c, SHADE, x - 4, y + 8, 10, 1); framed(c, '#6b4a32', x - 1, y + 4, 2, 4); }
  c.fillStyle = LINE; c.fillRect(x - 7, y - 7, 14, 12); c.fillStyle = still ? '#8b8693' : '#b98a52'; c.fillRect(x - 6, y - 6, 12, 10);
  c.fillStyle = still ? '#a5a1ab' : '#d3a86c'; c.fillRect(x - 6, y - 6, 12, 1);
}

/** The board of a place, with what it is for. */
export function board(c, kind, x, y, hangs, still) {
  plank(c, x, y, hangs, still);
  if (kind === 'shop') { // a purse, since the cart can't be seen on wood
    box(c, LINE, x - 2, y - 5, 4, 2); box(c, '#7a1f3d', x - 1, y - 3, 2, 1);
    box(c, LINE, x - 4, y - 2, 8, 5); box(c, LINE, x - 3, y - 3, 6, 1); box(c, '#a33256', x - 3, y - 2, 6, 4); box(c, '#ffd75e', x - 1, y - 1, 2, 2);
    return;
  }
  c.font = '8px system-ui, sans-serif'; c.textAlign = 'center'; c.fillStyle = '#16242b'; c.fillText(SIGNS[kind], x, y + 2);
}

const GOES = { up: [0, -1], left: [-1, 0], right: [1, 0], down: [0, 1] }, BEYOND = 2 * T;

/** How the ways to somewhere else are drawn: for each where it goes, the color it fades into, and where its sign stands.
    A way out along the side of a wider one, as at the gates of the capitals, leads away from that and has no sign. */
export function exits(floor, things) {
  const all = [...things].filter(t => t.kind === 'entry'), out = new Map(), pw = floor.w * T, ph = floor.h * T, px = floor.small.getContext('2d');
  for (const t of all) {
    const wide = t.out && t.h > t.w && all.find(o => o.out && o !== t && o.w > o.h && t.x < o.x + o.w + 2 * T && o.x < t.x + t.w + 2 * T && Math.abs(t.y + t.h - o.y) < 3 * T);
    const [dx, dy] = wide ? [Math.sign(t.x + t.w / 2 - wide.x - wide.w / 2), 0] : GOES[t.goes] || GOES.down;
    const edge = dx > 0 ? pw - t.x - t.w < T : dx < 0 ? t.x < T : dy > 0 ? ph - t.y - t.h < T : t.y < T; // it ends where the map does
    const x = Math.floor((t.x + t.w / 2 + dx * (t.w / 2 + T / 2)) / T), y = Math.floor((t.y + t.h / 2 + dy * (t.h / 2 + T / 2)) / T);
    let to = '11 13 18';
    if (t.out) { // the land outside: what is beyond, or in the corner of the map
      const at = [edge ? [0, 0] : [Math.max(0, Math.min(floor.w - 1, x)), Math.max(0, Math.min(floor.h - 1, y))], [floor.w - 1, floor.h - 1]].map(p => px.getImageData(...p, 1, 1).data).find(c => c[0] + c[1] + c[2] > 90);
      if (at) to = [...at].slice(0, 3).join(' ');
    }
    let sign = null;
    if (t.out && !wide) {
      const off = t.w >= 40 ? 15 : 9, side = dy ? [[t.x + t.w + off, t.y - 6 * dy + (dy < 0 ? t.h : 0)], [t.x - off, t.y - 6 * dy + (dy < 0 ? t.h : 0)]] : [[t.x + (dx < 0 ? t.w + 6 : -6), t.y - 10], [t.x + (dx < 0 ? t.w + 6 : -6), t.y + t.h + 10]];
      sign = side.find(([x, y]) => x > 8 && y > 8 && x < pw - 8 && y < ph - 8) || side[0];
    }
    out.set(t.id, { dx, dy, edge, to, sign, gate: t.out && !wide && dy !== 0 && t.w >= 40 });
  }
  return out;
}

/** A way to somewhere else: the ground goes on and is lost in the distance, and arrows drift along it. */
export function trail(c, floor, t, { dx, dy, edge, to }, time, still) {
  const along = dx ? t.w : t.h, [x, y, w, h] = [Math.max(0, t.x), Math.max(0, t.y), Math.min(t.w, floor.w * T - t.x), Math.min(t.h, floor.h * T - t.y)].map(Math.round);
  const fade = (x, y, w, h, from, till) => {
    const g = c.createLinearGradient(dx < 0 ? x + w : x, dy < 0 ? y + h : y, dx > 0 ? x + w : x, dy > 0 ? y + h : y);
    g.addColorStop(0, from); g.addColorStop(1, till); c.fillStyle = g; c.fillRect(x, y, w, h);
  };
  if (edge) { // the last row of the map again, out into the dark
    const pw = floor.w * T, ph = floor.h * T;
    for (let i = 0; i < BEYOND; i += T) {
      if (dy) c.drawImage(floor.picture, x, dy > 0 ? ph - T : 0, w, T, x, dy > 0 ? ph + i : -i - T, w, T);
      else c.drawImage(floor.picture, dx > 0 ? pw - T : 0, y, T, h, dx > 0 ? pw + i : -i - T, y, T, h);
    }
    const from = `rgb(${to} / 0)`, mid = `rgb(${to} / 0.55)`;
    const r = dy ? [x, dy > 0 ? y : -BEYOND, w, (dy > 0 ? ph - y : y + h) + BEYOND] : [dx > 0 ? x : -BEYOND, y, (dx > 0 ? pw - x : x + w) + BEYOND, h];
    fade(...r, from, mid); fade(...r, '#0b0d1200', '#0b0d12');
  } else fade(x, y, w, h, `rgb(${to} / 0)`, `rgb(${to} / 0.9)`);
  const mx = t.x + t.w / 2, my = t.y + t.h / 2, run = Math.max(along, 12);
  for (let i = 0; i < 2; i++) {
    const p = still ? i / 2 + 0.25 : (time / 1600 + i / 2) % 1, go = (p - 0.5) * run;
    c.save();
    c.globalAlpha = still ? 0.8 : 0.9 * Math.sin(p * Math.PI);
    c.translate(mx + dx * go, my + dy * go); c.rotate(Math.atan2(dy, dx));
    c.lineCap = c.lineJoin = 'round';
    for (const [color, width] of [['#16242b', 3.2], [t.out ? '#ffe9a8' : '#fff', 1.6]]) { c.strokeStyle = color; c.lineWidth = width; c.beginPath(); c.moveTo(-1.5, -3.5); c.lineTo(1.5, 0); c.lineTo(-1.5, 3.5); c.stroke(); }
    c.restore();
  }
}

/** The sign beside a way out, with an arrow, and the posts on either side of a wide one. */
export function pointer(c, t, { dx, dy, sign, gate: wide }) {
  if (wide) for (const x of [t.x - 2, t.x + t.w - 2]) {
    const y = dy > 0 ? t.y + 4 : t.y + t.h + 2;
    box(c, SHADE, x - 2, y, 9, 1); framed(c, '#8a5a34', x, y - 13, 4, 13); box(c, '#b98a52', x, y - 13, 1, 13); framed(c, '#b98a52', x - 1, y - 15, 6, 2);
  }
  if (!sign) return;
  const [x, y] = sign.map(Math.round);
  plank(c, x, y, false, false);
  c.save(); c.translate(x, y - 1); c.rotate(Math.atan2(dy, dx));
  c.fillStyle = '#3a2413'; c.beginPath(); c.moveTo(4, 0); c.lineTo(0, -4); c.lineTo(0, -1.3); c.lineTo(-4, -1.3); c.lineTo(-4, 1.3); c.lineTo(0, 1.3); c.lineTo(0, 4); c.closePath(); c.fill();
  c.restore();
}
