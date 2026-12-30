// Which screen the address stands for, and the ways between screens.
//
// Every history entry knows its place in line (n), the address before it (from),
// and for a duel where to go afterwards (back). They outlive a refresh.
import { toast } from './util.js';
import { hidePreview } from './cards.js';

const app = document.getElementById('app');
let routes = [], signIn = null;
let cleanup = null, turns = 0, at = 0, leaving = false;

export const here = () => history.state || { n: 0 };

/** Leaves the current screen and shows another. */
function screen(...kids) {
  cleanup?.();
  cleanup = null;
  hidePreview(true);
  app.replaceChildren(...kids);
}

const setTitle = t => { document.title = t ? t + ' · Darksteel Forge' : 'Darksteel Forge'; };

/** Shows the screen of the current address. */
export async function render() {
  const turn = ++turns, path = location.pathname;
  leaving = false;
  document.querySelectorAll('dialog').forEach(d => d.close());
  // What a screen draws with. It does nothing once somebody has moved on, so an
  // answer that comes late does not replace what they went to.
  const page = {
    current: () => turn === turns,
    screen: (...kids) => { if (page.current()) screen(...kids); },
    title: t => { if (page.current()) setTitle(t); },
    onLeave: f => { if (page.current()) cleanup = f; else f(); },
  };
  const { show, title, up = '/', args } = routes.map(r => ({ ...r, args: r.path.exec(path) })).find(r => r.args) || {};
  if (!show) return go('/', { replace: true });
  setTitle(title);
  try {
    await show(page, ...args.slice(1));
  } catch (e) {
    if (!page.current()) return;
    if (e.status === 401) { setTitle(''); signIn(page); return; }
    console.error(e);
    toast(e.message);
    if (path !== '/') await go(up, { replace: true });
  }
}

/** Goes to an address; replace leaves no way back to this one. */
export async function go(path, { replace, back } = {}) {
  if (path !== location.pathname) {
    const { n, from } = here();
    at = replace ? n : n + 1;
    history[replace ? 'replaceState' : 'pushState']({ n: at, from: replace ? from : location.pathname, back }, '', path);
    scrollTo(0, 0);
  }
  await render();
}

/** Changes the address of the screen that is shown, which stays as it is. */
export const rename = path => history.replaceState(here(), '', path);

/** Goes up to an address: back to it if that is where one came from. */
export async function leave(path) {
  if (leaving) return;
  if (here().from !== path || path === location.pathname) { await go(path, { replace: true }); return; }
  leaving = true;
  history.back();
}

/** Goes back to wherever one came from, or to path after opening the address directly. */
export const back = path => leave(here().from || path);

// A screen with something to lose has an unsaved().
const unsaved = () => app.firstElementChild?.unsaved?.();

addEventListener('popstate', () => {
  const { n } = here();
  if (n === at) return; // back again after staying
  if (unsaved() && !confirm('Discard your changes?')) { leaving = false; history.go(at - n); return; }
  at = n;
  render();
});
addEventListener('beforeunload', e => { if (unsaved()) e.preventDefault(); });

/** Begins. Each route has a path, show(page, ...parts of the path), a title, and up: where to go if it fails. */
export async function start(list, onSignIn) {
  routes = list;
  signIn = onSignIn;
  at = here().n;
  history.replaceState(here(), '', location.pathname);
  await render();
}
