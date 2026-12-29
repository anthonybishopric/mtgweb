// The pictures of people: a creature in three colors, written like "dragon-1e2050-2864d2-facd50".
import { h } from './util.js';

export const CREATURES = ['angel', 'artificer', 'bird', 'cat', 'demon', 'dragon', 'dwarf', 'elf', 'goblin', 'knight', 'merfolk', 'ooze', 'robot', 'shade', 'skeleton', 'spider', 'treefolk', 'vampire', 'wizard', 'wolf'];
// Colors that go together: the shadows, the main color and the light.
export const PALETTES = ['281438-c83c96-ffbee6', '141e50-2864d2-facd50', '1e2822-5a8c50-e1ebbe', '321414-be3c28-fac88c', '1c1c24-6e7484-f2f0e6', '2a1a10-96643c-f0d8a0',
  '10282d-1f8a8c-b8f5dc', '26103c-7a4cc8-9cf0ff', '1a1030-e0562e-ffe05a', '3a0a1e-8c1e3c-ff9a8a', '0e2a14-3fa648-f6f58c', '24304a-7fb2e0-ffffff'];

export function parse(text) {
  const [creature, ...colors] = (text || '').split('-');
  return CREATURES.includes(creature) && colors.length === 3 && colors.every(c => /^[0-9a-f]{6}$/.test(c)) ? { creature, colors } : null;
}
export const write = ({ creature, colors }) => [creature, ...colors].join('-');

/** The picture of somebody who has not made one, which their name decides. */
export function byName(name) {
  let n = 2166136261;
  for (const c of name || '') n = Math.imul(n ^ c.codePointAt(0), 16777619) >>> 0;
  return { creature: CREATURES[n % CREATURES.length], colors: PALETTES[(n >>> 8) % PALETTES.length].split('-') };
}

/** Three colors that go together, like harmony in server/avatar.go. */
export function harmony() {
  const between = (a, b) => a + Math.random() * (b - a), hsl = (h, s, l) => [0, 8, 4].map(n => {
    const k = (n + h / 30 + 24) % 12;
    return Math.round((l - s * Math.min(l, 1 - l) * Math.max(-1, Math.min(k - 3, 9 - k, 1))) * 255).toString(16).padStart(2, '0');
  }).join('');
  const hue = between(0, 360), turn = between(25, 65) * (Math.random() < .5 ? 1 : -1), shine = Math.random() < 1 / 3 ? hue + 180 : hue + turn;
  return [hsl(hue - turn / 2, between(.35, .6), between(.11, .17)), hsl(hue, between(.45, .8), between(.42, .55)), hsl(shine, between(.6, .95), between(.78, .87))];
}

const files = new Map(); // creature to a promise of its PNG
const load = c => {
  if (!files.has(c)) {
    files.set(c, fetch(`/avatars/${c}.png`).then(async r => {
      if (!r.ok) throw new Error('a picture is missing');
      return new Uint8Array(await r.arrayBuffer());
    }).catch(e => { files.delete(c); throw e; }));
  }
  return files.get(c);
};

function crc(bytes) {
  let n = 0xffffffff;
  for (const b of bytes) { n ^= b; for (let i = 0; i < 8; i++) n = n & 1 ? n >>> 1 ^ 0xedb88320 : n >>> 1; }
  return ~n >>> 0;
}

/** The address of a picture. It is the file with other colors in its palette, which cmd/avatars always writes at the same place. */
async function paint({ creature, colors }) {
  const b = (await load(creature)).slice();
  colors.forEach((c, i) => { for (let k = 0; k < 3; k++) b[44 + i * 3 + k] = parseInt(c.slice(k * 2, k * 2 + 2), 16); });
  new DataView(b.buffer).setUint32(53, crc(b.subarray(37, 53)));
  return 'data:image/png;base64,' + btoa(String.fromCharCode(...b));
}

/** Changes what a picture shows. */
export function repaint(img, look) {
  const text = write(look);
  if (img.dataset.look === text) return;
  img.dataset.look = text;
  paint(look).then(src => { if (img.dataset.look === text) img.src = src; }).catch(() => {});
}

/** Shows somebody's picture, or the one that goes with their name. */
export const dress = (img, text, name) => repaint(img, parse(text) || byName(name));

export function avatar(text, name) {
  const img = h('img.avatar', { alt: '', width: 128, height: 128, draggable: false });
  if (name !== undefined) dress(img, text, name);
  return img;
}
