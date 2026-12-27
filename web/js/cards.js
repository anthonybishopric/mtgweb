// Card faces: reading them from scripts, and drawing them.
import { h, api, setting } from './util.js';

const faces = new Map(); // by definition key

/** Reads what a card looks like from its script. */
export function learn(defs) {
  for (const [key, src] of Object.entries(defs || {})) {
    const f = { name: '', cost: '', types: '', pt: '', text: '', colors: 0, token: key.startsWith('token:') };
    for (const line of src.split('\n')) {
      const i = line.indexOf(':');
      const v = line.slice(i + 1);
      switch (line.slice(0, i)) {
        case 'Name': f.name = v; break;
        case 'ManaCost': f.cost = v === 'no cost' ? '' : v; break;
        case 'Types': f.types = v; break;
        case 'PT': f.pt = v; break;
        case 'Oracle': f.text = v.replaceAll('\\n', '\n'); break;
        case 'Colors': f.named = v; break;
      }
    }
    f.colors = colorsOf(f);
    faces.set(key, f);
  }
}

const LETTERS = 'WUBRG';
function colorsOf(f) {
  let c = 0;
  for (let i = 0; i < 5; i++) {
    if (f.cost.includes(LETTERS[i]) || f.named?.toLowerCase().includes(['white', 'blue', 'black', 'red', 'green'][i])) c |= 1 << i;
  }
  return c;
}

export const face = key => faces.get(key);

/** Fetches faces by name for the shop and deck screens. */
export async function fetchFaces(names) {
  const need = [...new Set(names)].filter(n => !faces.get(n)?.rarity);
  for (let i = 0; i < need.length; i += 300) {
    const got = await api('faces', { names: need.slice(i, i + 300) });
    for (const [n, f] of Object.entries(got)) faces.set(n, f);
  }
}

export function frameColor(f) {
  if (!f) return 'back';
  const c = [...LETTERS].filter((_, i) => f.colors & (1 << i));
  if (c.length > 1) return 'gold';
  if (c.length === 1) return c[0].toLowerCase();
  if (f.types.includes('Land')) {
    const b = ['Plains', 'Island', 'Swamp', 'Mountain', 'Forest'].findIndex(t => f.types.includes(t));
    return b >= 0 ? LETTERS[b].toLowerCase() + ' land' : 'land';
  }
  return 'grey';
}

export function pip(sym) {
  const s = sym.replace('/', '');
  const known = s === 'T' ? '⤵' : s;
  const cls = s.length === 2 && !/\d/.test(s) ? 'pip.' + s[0].toLowerCase() + '.half' : 'pip' + (/^[WUBRGC]$/.test(s) ? '.' + s.toLowerCase() : '');
  return h('i.' + cls, { title: s === 'T' ? 'Tap' : s }, known);
}

export const costPips = cost => h('span.cost', null, ...cost.split(' ').filter(Boolean).map(pip));

/** Rules text with {G} and {T} drawn as symbols. */
export function rules(text) {
  return text.split('\n').map(p => h('p', null, ...p.split(/(\{[^}]+\})/).filter(Boolean).map(t => t[0] === '{' ? pip(t.slice(1, -1)) : t)));
}

/** Art comes from Scryfall straight to the browser, unless it is switched off. */
export function art(f) {
  if (!f || f.token || !setting('art', true)) return null;
  const img = h('img', { alt: '', loading: 'lazy', decoding: 'async', draggable: false, onerror: () => img.remove() });
  img.src = 'https://api.scryfall.com/cards/named?format=image&version=art_crop&exact=' + encodeURIComponent(f.name);
  return img;
}

/** Fills an element with a small card. */
export function drawCard(el, f) {
  el.className = 'card ' + frameColor(f);
  if (!f) { el.replaceChildren(); return; }
  el.replaceChildren(
    h('span.top', null, h('b', null, f.name), costPips(f.cost)),
    h('span.art', null, art(f)),
    h('span.type', null, f.types.replace(/^(Basic|Legendary) /, '')),
    ...(f.pt ? [h('span.pt', null, f.pt)] : []),
  );
}

export function cardButton(name, props) {
  const el = h('button', { type: 'button', ...props });
  drawCard(el, face(name));
  previewOn(el, () => face(name));
  return el;
}

/** Shows a large readable card beside whatever the pointer or focus is on. */
export function previewOn(el, getFace, getExtra) {
  const box = document.getElementById('preview');
  const show = () => {
    const f = getFace();
    if (!f) return;
    const extra = getExtra?.();
    const card = h('div');
    card.className = 'big ' + frameColor(f);
    card.append(
      h('div.top', null, h('b', null, f.name), costPips(f.cost)),
      h('div.art', null, art(f)),
      h('div.type', null, f.types),
      h('div.rules', null, ...rules(f.text || ''), extra ? h('p.now', null, extra) : null),
      ...(f.pt ? [h('div.pt', null, f.pt)] : []),
    );
    box.replaceChildren(card);
    box.hidden = false;
    const r = el.getBoundingClientRect();
    const w = box.offsetWidth, ht = box.offsetHeight;
    const right = r.right + 12 + w < innerWidth;
    box.style.left = Math.max(8, right ? r.right + 12 : r.left - w - 12) + 'px';
    if (el.closest('.hand')) { // above, so that the rest of the hand stays readable
      box.style.left = Math.min(Math.max(8, r.left + r.width / 2 - w / 2), innerWidth - w - 8) + 'px';
      box.style.top = Math.max(8, r.top - ht - 22) + 'px';
      return;
    }
    box.style.top = Math.min(Math.max(8, r.top + r.height / 2 - ht / 2), innerHeight - ht - 8) + 'px';
  };
  const hide = () => { box.hidden = true; };
  el.addEventListener('pointerenter', e => { if (e.pointerType !== 'touch') show(); });
  el.addEventListener('pointerleave', hide);
  el.addEventListener('focus', () => { if (el.matches(':focus-visible')) show(); });
  el.addEventListener('blur', hide);
}
export const hidePreview = () => { document.getElementById('preview').hidden = true; };
