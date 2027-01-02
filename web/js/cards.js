// Card faces: reading them from scripts, and drawing them.
import { h, api, setting } from './util.js';

const HIDDEN = { name: 'Face-down creature', cost: '', types: 'Creature', pt: '2/2', text: 'Nobody but its controller knows what this is.', colors: 0, token: true };
const faces = new Map([['facedown', HIDDEN], ['facedown ward', { ...HIDDEN, text: HIDDEN.text + '\nWard {2}' }]]); // by definition key

/** Makes two faces the sides of one card. */
function join(front, back) {
  front.other = back;
  back.other = front;
  back.art = front.art;
  back.flips = /DoubleFaced|Modal/.test(front.mode || ''); // it has a picture of its own
  front.sideways = front.types.includes('Battle') || front.mode === 'Split' && !/^Aftermath/.test(back.text);
  back.sideways = front.mode === 'Split' && front.sideways;
}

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
          case 'K': if (v.startsWith('Prototype:')) f.small = v.split(':').slice(1); break;
        }
      }
      f.colors = colorsOf(f);
      return f;
    });
    faces.set(key, sides[0]);
    const s = sides[0].small; // what it is like when cast for its prototype cost
    if (s) {
      const f = { ...sides[0], cost: s[0], pt: s[1] + '/' + s[2] };
      faces.set(key + '//p', { ...f, colors: colorsOf(f) });
    }
    if (sides[1]?.name) {
      join(sides[0], sides[1]);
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
    if (f.cost.includes(LETTERS[i]) || f.named === 'all' || f.named?.toLowerCase().includes(['white', 'blue', 'black', 'red', 'green'][i])) c |= 1 << i;
  }
  return c;
}

/** What several cards make as one creature: the first with the rules of the others. */
function merged(key) {
  const [top, ...rest] = key.split('//&').filter(Boolean).map(k => faces.get(k));
  if (!top || rest.some(f => !f)) return;
  const f = { ...top, other: undefined, text: [top.text, ...rest.map(x => `Under it, ${x.name}: ${x.text}`)].filter(Boolean).join('\n') };
  faces.set(key, f);
  return f;
}

/** What an effect turned face down as something else than a 2/2 creature, such as "facedown:Artifact Creature Cyberman:2/2". */
function facedown(key) {
  const [, types, pt] = key.split(':');
  const f = { ...HIDDEN, name: pt ? HIDDEN.name : `Face-down ${types.split(' ')[0].toLowerCase()}`, types, pt };
  faces.set(key, f);
  return f;
}
export const face = key => faces.get(key) || (key?.startsWith('facedown:') ? facedown(key) : null) || (key?.endsWith('//&') ? merged(key) : faces.get(key?.replace(/\/\/[fc]$/, '')));

/** A face as it is on a certain printing: art is one of Scryfall's pictures. */
const printings = new WeakMap(); // by face, then by picture
export function printed(f, art) {
  if (!f || !art || f.art === art) return f;
  let all = printings.get(f);
  if (!all) printings.set(f, all = new Map());
  if (!all.has(art)) all.set(art, { ...f, art, other: f.other && { ...f.other, art } });
  return all.get(art);
}

/** The face of a card in a game. What is a copy of another card has no printing. */
export const faceOf = c => printed(face(defOf(c)), c?.as && !c.as.startsWith(c.def + '//') ? '' : c?.art);

/** Fetches faces by name for the shop and deck screens. */
export async function fetchFaces(names) {
  const need = [...new Set(names)].filter(n => !faces.get(n)?.rarity);
  for (let i = 0; i < need.length; i += 300) {
    const got = await api('faces', { names: need.slice(i, i + 300) });
    for (const [n, f] of Object.entries(got)) {
      if (f.other) join(f, f.other);
      faces.set(n, f);
    }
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

const picture = (f, size) => `https://cards.scryfall.io/${size}/${f.flips ? 'back' : 'front'}/${f.art[0]}/${f.art[1]}/${f.art}.jpg`;

/** Art comes from Scryfall straight to the browser, unless it is switched off. */
export function art(f) {
  if (!f?.art || !setting('art', true)) return null;
  const img = h('img', { alt: '', loading: 'lazy', decoding: 'async', draggable: false, onerror: () => img.remove() });
  img.src = picture(f, 'art_crop');
  return img;
}

/**
 * The printed card, and its other side if that has a picture of its own and there
 * is room. Calls ready once it can be shown, which is at once if the browser has it.
 */
function photo(f, extra, ready) {
  if (!f.art || !setting('art', true)) return;
  const two = f.other && (f.flips || f.other.flips);
  const both = two && innerWidth >= 700;
  const imgs = (both ? [f, f.other] : [f]).map(x => {
    const img = h('img', { alt: x.name, draggable: false });
    img.src = picture(x, 'large');
    return h('div.photo' + (x.sideways ? '.sideways' : ''), null, img);
  });
  const other = two && !both && h('div', null, h('b', null, f.other.name, ' ', costPips(f.other.cost)), ' ', f.other.types, ...rules(f.other.text || ''));
  const all = h('div.photos', null, h('div.sides', null, ...imgs), ...(extra || other ? [h('div.under', null, extra && h('b', null, extra), other || null)] : []));
  const waiting = imgs.map(p => p.firstChild).filter(i => !i.complete);
  if (!waiting.length) ready(all);
  else Promise.all(waiting.map(i => new Promise((yes, no) => { i.onload = yes; i.onerror = no; }))).then(() => ready(all), () => {}); // without it the drawn card stays
}

/** Fills an element with a small card: the printed one, or one drawn here for as long as there is no picture. */
export function drawCard(el, f) {
  el.className = 'card ' + frameColor(f);
  if (!f) { el.replaceChildren(); return; }
  const real = f.art && setting('art', true) && h('img.print', { alt: '', decoding: 'async', draggable: false });
  if (real) {
    // A picture that has loaded is still blank until it is decoded.
    const show = () => { if (real.parentNode === el) el.classList.add('real'); };
    real.onload = () => real.decode().then(show, show);
    real.onerror = () => { real.remove(); el.querySelector('.art')?.append(art(f) || ''); };
    real.src = picture(f, 'normal');
  }
  el.replaceChildren(...(real ? [real] : []),
    h('span.top', null, h('b', null, f.name), costPips(f.cost)),
    h('span.art'),
    h('span.type', null, f.types.replace(/^(Basic|Legendary) /, '')),
    ...(f.pt || f.loy ? [h('span.pt', null, f.pt || f.loy)] : []),
  );
}

const RARITY = { C: 'Common', U: 'Uncommon', R: 'Rare', M: 'Mythic rare', S: 'Special' };

/** f is a face, or a card's name. rarity is a letter, for where it matters. */
export function cardButton(f, props, rarity) {
  if (typeof f === 'string') f = face(f);
  const el = h('button', { type: 'button', ariaLabel: f?.name, ...props });
  drawCard(el, f);
  const word = RARITY[rarity];
  if (word) el.append(h('span.rar.rar-' + rarity, { title: word }, rarity));
  previewOn(el, () => f, () => word);
  return el;
}

/** A card that can be read, as drawn here. */
function drawLarge(f, extra) {
  const card = h('div', null,
    h('div.top', null, h('b', null, f.name), costPips(f.cost)),
    h('div.art', null, art(f)),
    h('div.type', null, f.types),
    h('div.rules', null, ...rules(f.text || ''), extra ? h('p.now', null, extra) : null),
    f.other ? h('div.other', null, h('b', null, f.other.name, ' ', costPips(f.other.cost)), h('small', null, f.other.types + (f.other.pt ? ' ' + f.other.pt : '')), ...rules(f.other.text || '')) : null,
    f.pt || f.loy ? h('div.pt', null, f.pt || f.loy) : null);
  card.className = 'big ' + frameColor(f);
  return card;
}

/** A card that can be read, to put on a page: the printed one once that has loaded. */
export function largeCard(f) {
  const box = h('div.large', null, drawLarge(f));
  photo(f, null, all => box.replaceChildren(all));
  return box;
}

const HOLD = 350; // milliseconds of touching a card before it is shown large
let press = null; // the touch that may become a long press, or has
// What a long press shows stays until the next touch, which does nothing else.
let pinned = false, dismissed = false;

// One set of listeners for every card: the one that was touched may be redrawn
// or gone by the time the finger lifts.
const endPress = () => {
  if (!press) return;
  clearTimeout(press.timer);
  press.over = true;
};
addEventListener('pointerup', endPress);
addEventListener('pointercancel', endPress); // such as when the page scrolls instead
addEventListener('pointermove', e => { if (press && !press.over && !press.shown && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 10) endPress(); });
addEventListener('pointerdown', () => {
  press = null;
  dismissed = pinned;
  if (pinned) hidePreview(true);
}, true);
// Letting go of a card that was only being read does not click it.
addEventListener('click', e => {
  if (!e.detail || !press?.shown && !dismissed) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  press = null;
  dismissed = false;
}, true);
addEventListener('contextmenu', e => { if (press) e.preventDefault(); }); // Android's long press

/**
 * Shows a large readable card beside whatever the pointer or focus is on, or
 * after a finger has rested on it: the printed card, or until that has loaded, and with
 * card art switched off, one drawn here.
 */
export function previewOn(el, getFace, getExtra) {
  const box = document.getElementById('preview');
  const show = touch => {
    if (pinned) return false;
    const f = getFace();
    if (!f) return false;
    const extra = getExtra?.();
    const card = drawLarge(f, extra);
    box.replaceChildren(card);
    box.hidden = false;
    box.hidePopover?.(); // shown again, it is above any dialog
    box.showPopover?.();
    place(touch);
    photo(f, extra, all => { if (box.firstChild === card) { box.replaceChildren(all); place(touch); } });
    return true;
  };
  const place = touch => {
    const r = el.getBoundingClientRect();
    const w = box.offsetWidth, ht = box.offsetHeight;
    if (touch) { // clear of the finger, on the side with more room
      const above = r.top > innerHeight - r.bottom;
      box.style.left = Math.max(8, Math.min(r.left + r.width / 2 - w / 2, innerWidth - w - 8)) + 'px';
      box.style.top = Math.max(8, above ? r.top - ht - 16 : Math.min(r.bottom + 16, innerHeight - ht - 8)) + 'px';
      return;
    }
    const right = r.right + 12 + w < innerWidth;
    box.style.left = Math.max(8, right ? r.right + 12 : r.left - w - 12) + 'px';
    if (el.closest('.hand')) { // above, so that the rest of the hand stays readable
      box.style.left = Math.min(Math.max(8, r.left + r.width / 2 - w / 2), innerWidth - w - 8) + 'px';
      box.style.top = Math.max(8, r.top - ht - 22) + 'px';
      return;
    }
    box.style.top = Math.max(8, Math.min(r.top + r.height / 2 - ht / 2, innerHeight - ht - 8)) + 'px';
  };
  el.addEventListener('pointerenter', e => { if (e.pointerType === 'mouse') show(); });
  el.addEventListener('pointerleave', e => { if (e.pointerType === 'mouse') hidePreview(); });
  el.addEventListener('pointerdown', e => {
    if (e.pointerType === 'mouse' || !e.isPrimary) return;
    const p = press = { x: e.clientX, y: e.clientY };
    p.timer = setTimeout(() => { if (press === p && el.isConnected) p.shown = pinned = show(true); }, HOLD);
  });
  el.addEventListener('focus', () => { if (el.matches(':focus-visible')) show(); });
  el.addEventListener('blur', hidePreview);
}
/** Hides the large card. One that a long press shows stays through changes on the page, unless it must go. */
export function hidePreview(must) {
  if (pinned && must !== true) return;
  pinned = false;
  const box = document.getElementById('preview');
  box.hidden = true;
  box.hidePopover?.();
}
