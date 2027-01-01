// The keys of the adventure, which are Forge's. A button that has one is marked with
// it, and the key presses the button, so a key never does what nobody can click.

const HINT = { escape: 'Esc', enter: '↵', f4: 'F4' };

/** Gives a button a key, named as in KeyboardEvent.key but in lower case. */
export function keyed(button, key) {
  button.dataset.key = key;
  button.dataset.hint = HINT[key] || key.toUpperCase();
  button.setAttribute('aria-keyshortcuts', { escape: 'Escape', enter: 'Enter' }[key] || key.toUpperCase());
  return button;
}

const seen = e => e.getClientRects().length > 0;

addEventListener('keydown', e => {
  if (!location.pathname.startsWith('/adventure') || e.defaultPrevented || e.repeat || e.metaKey || e.ctrlKey || e.altKey || document.querySelector('dialog[open]')) return;
  const key = e.key.toLowerCase(), on = e.target.closest?.('input, textarea, select');
  if (on) { // there, letters are for typing, and Escape is the way out of it
    if (key === 'escape') on.blur();
    return;
  }
  const speech = document.querySelector('.speech:not([hidden])');
  if (speech) { // up and down go through the answers, and Enter gives the one that is lit
    const step = { arrowup: -1, w: -1, arrowdown: 1, s: 1 }[key], all = [...speech.querySelectorAll('button:not(:disabled)')];
    if (!step || !all.length) return;
    e.preventDefault();
    const at = all.indexOf(document.activeElement);
    all[at < 0 ? 0 : (at + step + all.length) % all.length].focus();
    return;
  }
  if (key === 'enter' && e.target.closest?.('button, a, summary')) return; // it presses that
  const b = key === 'escape' && document.querySelector('.larger.on') || [...document.querySelectorAll('[data-key]')].find(b => b.dataset.key === key && !b.disabled && seen(b));
  if (!b) return;
  e.preventDefault();
  b.click();
});
