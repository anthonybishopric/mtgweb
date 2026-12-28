// Card faces: reading them from scripts, and drawing them.
import { h, api, setting } from './util.js';

const HIDDEN = { name: 'Face-down creature', cost: '', types: 'Creature', pt: '2/2', text: 'Nobody but its controller knows what this is.', colors: 0, token: true };
const faces = new Map([['facedown', HIDDEN], ['facedown ward', { ...HIDDEN, text: HIDDEN.text + '\nWard {2}' }]]); // by definition key

/** Reads what a card looks like from its script. */
export function learn(defs) {
  for (const [key, src] of Object.entries(defs || {})) {
    const sides = src.split(/^ALTERNATE$/m).map((text, side) => {
      const f = { name: '', cost: '', types: '', pt: '', text: '', colors: 0, token: key.startsWith('token:'), back: side > 0 };
      for (const line of text.split('\n')) {
        const i = line.indexOf(':');
        const v = line.slice(i + 1);
        switch (line.slice(0, i)) {
          case 'Name': f.name = v; break;
          case 'Art': f.art = v; break;
          case 'ManaCost': f.cost = v === 'no cost' ? '' : v; break;
          case 'Types': f.types = v; break;
          case 'PT': f.pt = v; break;
          case 'Loyalty': case 'Defense': f.loy = v; break;
          case 'Oracle': f.text = v.replaceAll('\\n', '\n'); break;
          case 'Colors': f.named = v; break;
          case 'AlternateMode': f.mode = v; break;
        }
      }
      f.colors = colorsOf(f);
      return f;
    });
    faces.set(key, sides[0]);
    if (sides[1]?.name) {
      sides[0].other = sides[1];
      sides[1].other = sides[0];
      sides[1].art = sides[0].art;
      sides[1].flips = /DoubleFaced|Modal/.test(sides[0].mode || '');
      faces.set(key + '//2', sides[1]);
    }
  }
}

/** The definition a card in a game has now: another card's, or its other side. */
export const defOf = c => c?.as || (c?.def ? c.def + (c.side === 1 ? '//2' : '') : '');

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

/** Text with {G} and {T} drawn as symbols. */
export const symbols = text => text.split(/(\{[^}]+\})/).filter(Boolean).map(t => t[0] === '{' ? pip(t.slice(1, -1)) : t);
export const rules = text => text.split('\n').map(p => h('p', null, ...symbols(p)));

/** Art comes from Scryfall straight to the browser, unless it is switched off. */
export function art(f) {
  if (!f?.art || !setting('art', true)) return null;
  const img = h('img', { alt: '', loading: 'lazy', decoding: 'async', draggable: false, onerror: () => img.remove() });
  img.src = `https://cards.scryfall.io/art_crop/${f.flips ? 'back' : 'front'}/${f.art[0]}/${f.art[1]}/${f.art}.jpg`;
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
    ...(f.pt || f.loy ? [h('span.pt', null, f.pt || f.loy)] : []),
  );
}

export function cardButton(name, props) {
  const el = h('button', { type: 'button', ...props });
  drawCard(el, face(name));
  previewOn(el, () => face(name));
  return el;
}

const HOLD = 350; // milliseconds of touching a card before it is shown large
let press = null; // the touch that may become a long press, or has

// One set of listeners for every card: the one that was touched may be redrawn
// or gone by the time the finger lifts.
const endPress = () => {
  if (!press) return;
  clearTimeout(press.timer);
  if (press.shown) hidePreview();
  press.over = true;
};
addEventListener('pointerup', endPress);
addEventListener('pointercancel', endPress); // such as when the page scrolls instead
addEventListener('pointermove', e => { if (press && !press.over && !press.shown && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 10) endPress(); });
addEventListener('pointerdown', () => { press = null; }, true);
// Letting go of a card that was only being read does not click it.
addEventListener('click', e => { if (press?.shown && e.detail) { e.preventDefault(); e.stopImmediatePropagation(); press = null; } }, true);
addEventListener('contextmenu', e => { if (press) e.preventDefault(); }); // Android's long press

/**
 * Shows a large readable card beside whatever the pointer or focus is on, or
 * while a finger rests on it.
 */
export function previewOn(el, getFace, getExtra) {
  const box = document.getElementById('preview');
  const show = touch => {
    const f = getFace();
    if (!f) return false;
    const extra = getExtra?.();
    const card = h('div');
    card.className = 'big ' + frameColor(f);
    card.append(...[
      h('div.top', null, h('b', null, f.name), costPips(f.cost)),
      h('div.art', null, art(f)),
      h('div.type', null, f.types),
      h('div.rules', null, ...rules(f.text || ''), extra ? h('p.now', null, extra) : null),
      f.other ? h('div.other', null, h('b', null, f.other.name, ' ', costPips(f.other.cost)), h('small', null, f.other.types + (f.other.pt ? ' ' + f.other.pt : '')), ...rules(f.other.text || '')) : null,
      ...(f.pt || f.loy ? [h('div.pt', null, f.pt || f.loy)] : []),
    ].filter(Boolean));
    box.replaceChildren(card);
    box.hidden = false;
    box.hidePopover?.(); // shown again, it is above any dialog
    box.showPopover?.();
    const r = el.getBoundingClientRect();
    const w = box.offsetWidth, ht = box.offsetHeight;
    if (touch) { // clear of the finger, on the side with more room
      const above = r.top > innerHeight - r.bottom;
      box.style.left = Math.max(8, Math.min(r.left + r.width / 2 - w / 2, innerWidth - w - 8)) + 'px';
      box.style.top = Math.max(8, above ? r.top - ht - 16 : Math.min(r.bottom + 16, innerHeight - ht - 8)) + 'px';
      return true;
    }
    const right = r.right + 12 + w < innerWidth;
    box.style.left = Math.max(8, right ? r.right + 12 : r.left - w - 12) + 'px';
    if (el.closest('.hand')) { // above, so that the rest of the hand stays readable
      box.style.left = Math.min(Math.max(8, r.left + r.width / 2 - w / 2), innerWidth - w - 8) + 'px';
      box.style.top = Math.max(8, r.top - ht - 22) + 'px';
      return true;
    }
    box.style.top = Math.min(Math.max(8, r.top + r.height / 2 - ht / 2), innerHeight - ht - 8) + 'px';
    return true;
  };
  el.addEventListener('pointerenter', e => { if (e.pointerType !== 'touch') show(); });
  el.addEventListener('pointerleave', e => { if (e.pointerType !== 'touch') hidePreview(); });
  el.addEventListener('pointerdown', e => {
    if (e.pointerType !== 'touch' || !e.isPrimary) return;
    const p = press = { x: e.clientX, y: e.clientY };
    p.timer = setTimeout(() => { if (press === p && el.isConnected) p.shown = show(true); }, HOLD);
  });
  el.addEventListener('focus', () => { if (el.matches(':focus-visible')) show(); });
  el.addEventListener('blur', hidePreview);
}
export function hidePreview() {
  const box = document.getElementById('preview');
  box.hidden = true;
  box.hidePopover?.();
}
