// The question that comes before something is bought.
import { h, btn, dialog } from './util.js';
import { face, largeCard } from './cards.js';

const gold = n => `${n.toLocaleString('en')} gold`;

/** A button that does nothing at first, as it may be under the finger that is tapping twice, and that works once. */
export function deliberate(b) {
  const can = !b.disabled;
  b.disabled = true;
  if (can) setTimeout(() => { b.disabled = false; }, 450);
  b.addEventListener('click', () => { b.disabled = true; });
  return b;
}

/** Shows something for sale with its price. buy is called if they want it; the dialog is gone once it is done. */
export function offer({ name, text, card, price }, purse, buy) {
  const left = purse - price, yes = btn('Buy', async () => { try { await buy(); } finally { d.close(); } }, '.main');
  yes.disabled = left < 0;
  const d = dialog(h('h2', null, name), card && largeCard(face(name)), text && h('p', null, text),
    h('p' + (left < 0 ? '.dear' : ''), null, left < 0 ? `It costs ${gold(price)}, and you have ${gold(purse)}.` : `It costs ${gold(price)}. You will have ${gold(left)} left.`),
    h('div.buttons', null, deliberate(yes), btn('Cancel', () => d.close(), '.quiet')));
  d.classList.add('offer');
}
