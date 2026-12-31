// The page about oneself: name, picture and signing in.
import { h, api, btn, guard, toast } from './util.js';
import { leave, render } from './router.js';
import { CREATURES, PALETTES, avatar, byName, harmony, parse, repaint, write } from './avatar.js';

const any = l => l[Math.floor(Math.random() * l.length)];
const PARTS = ['Shadow', 'Main', 'Light'];

export async function account({ screen }, config) {
  const me = await api('me');
  const look = parse(me.avatar) || byName(me.name);
  const name = h('input', { id: 'name', maxLength: 24, required: true, value: me.name, autocomplete: 'nickname', oninput: () => mark() });
  const speed = h('select', { id: 'speed', onchange: () => mark() }, h('option', { value: '' }, 'Normal'), h('option', { value: 'slow' }, 'Slow: everything takes twice as long'));
  speed.value = me.speed;
  const now = () => [name.value.trim(), write(look), speed.value].join();
  let kept = now();
  const dirty = () => now() !== kept;

  const big = avatar(), save = btn('Save', store, '.main');
  const creatures = CREATURES.map(c => {
    const img = avatar();
    const title = c[0].toUpperCase() + c.slice(1);
    return { c, img, el: h('button.creature', { type: 'button', title, ariaLabel: title, onclick: () => { look.creature = c; draw(); } }, img) };
  });
  const inks = PARTS.map((p, i) => h('input', { type: 'color', id: 'ink' + i, oninput: e => { look.colors[i] = e.target.value.slice(1).toLowerCase(); draw(); } }));
  const palettes = PALETTES.map(p => h('button.palette', { type: 'button', ariaLabel: 'Colors ' + p.split('-').map(c => '#' + c).join(', '), onclick: () => { look.colors = p.split('-'); draw(); } },
    ...p.split('-').map(c => h('i', { style: `background:#${c}` }))));

  let later = 0;
  function draw() {
    repaint(big, look);
    inks.forEach((x, i) => { x.value = '#' + look.colors[i]; });
    creatures.forEach(x => x.el.setAttribute('aria-pressed', x.c === look.creature));
    // Somebody who drags through colors asks for many pictures.
    cancelAnimationFrame(later);
    later = requestAnimationFrame(() => creatures.forEach(x => repaint(x.img, { ...look, creature: x.c })));
    mark();
  }
  const mark = () => { save.disabled = !dirty(); };
  async function store() {
    const sent = speed.value, r = await api('account', { name: name.value, avatar: write(look), speed: sent });
    name.value = r.name;
    kept = [r.name, r.avatar, sent].join();
    mark();
    toast('Saved');
  }

  const sheet = h('form.sheet.mid.account', { onsubmit: guard(async e => { e.preventDefault(); await store(); }) },
    h('header.bar', null, h('h1', null, 'Your account'), h('div.buttons', null, save, btn('Back', () => leave('/'), '.quiet'))),
    h('div.portrait', null, big, h('div', null,
      h('label', { htmlFor: 'name' }, 'Name'), name,
      h('div.inks', null, ...PARTS.map((p, i) => h('label', { htmlFor: 'ink' + i }, inks[i], p))),
      h('div.buttons', null, btn('Surprise me', () => {
        look.creature = any(CREATURES);
        look.colors = harmony();
        draw();
      }), btn('Swap light and dark', () => { look.colors.reverse(); draw(); })))),
    h('h2', null, 'Colors'), h('div.palettes', null, ...palettes),
    h('h2', null, 'Creature'), h('div.creatures', null, ...creatures.map(x => x.el)),
    h('h2', null, 'Games'),
    h('div', null, h('label', { htmlFor: 'speed' }, 'Speed of the animations'), speed),
    h('h2', null, 'Signing in'),
    h('p', null, me.guest ? 'You are a guest, known only to this browser.' : `Signed in as ${me.email}.`),
    h('div.buttons', null,
      me.guest && config.google && h('a.button', { href: '/auth/google' }, 'Sign up with Google'),
      btn(me.guest ? 'Leave this guest' : 'Sign out', async () => {
        if (me.guest && !confirm('Nobody can get back to a guest who leaves. Leave anyway?')) return;
        await api('signout', {});
        kept = now();
        await leave('/');
      }, '.quiet')));
  sheet.unsaved = dirty;
  screen(sheet);
  draw();
}
