// Small helpers shared by every screen.

/** Builds an element: h('div.card', {onclick}, child, 'text'). */
export function h(spec, props, ...kids) {
  const [tag, ...cls] = spec.split('.');
  const el = document.createElement(tag || 'div');
  if (cls.length) el.className = cls.join(' ');
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'style') el.style.cssText = v;
    else if (k in el && k !== 'list') el[k] = v;
    else el.setAttribute(k, v);
  }
  el.append(...kids.flat().filter(k => k != null && k !== false));
  return el;
}

// The adventure that this page shows, so that it cannot change another one.
let on = '';

// The version of the site that this page came with, and the one that the server has now.
let mine = null, served = null;
/** Whether the page is older than the server, so that it should be loaded anew. Not again within a minute, as two servers take turns during an update. */
export const outdated = () => mine !== served && Date.now() - setting('renewed', 0) > 60000;

export async function api(path, body) {
  // A phone that was away may wait forever on a connection that is long dead.
  const signal = AbortSignal.timeout?.(20000);
  const res = await fetch('/api/' + path, body === undefined ? { signal } : {
    method: 'POST', headers: { 'Content-Type': 'application/json', ...(on && path.startsWith('adventure/') && { 'X-Adventure': on }) }, body: JSON.stringify(body), signal,
  }).catch(e => { throw e.name === 'TimeoutError' ? new Error('the server did not answer, so try again') : e; });
  served = res.headers.get('X-Version') || served;
  mine ??= served;
  const out = await res.json().catch(() => ({ error: 'the server sent something unreadable' }));
  if (!res.ok) throw Object.assign(new Error(out.error || 'the request failed'), { status: res.status });
  if (/^adventure(\?|$)/.test(path)) on = String(out.save.seed);
  return out;
}

let toastTimer;
export function toast(text) {
  const t = document.getElementById('toast');
  t.textContent = text[0].toUpperCase() + text.slice(1);
  t.classList.add('on');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove('on'), 3500);
}

/** Runs an async handler and shows its error instead of losing it. */
export const guard = f => async (...a) => {
  try { return await f(...a); } catch (e) { console.error(e); toast(e.message); }
};

/** A button whose handler may be async. */
export const btn = (text, onclick, cls = '') => h('button' + cls, { type: 'button', onclick: guard(onclick) }, text);

export function setting(key, fallback) {
  try { return JSON.parse(localStorage.getItem('mtgweb.' + key)) ?? fallback; } catch { return fallback; }
}
export function setSetting(key, value) {
  try { localStorage.setItem('mtgweb.' + key, JSON.stringify(value)); } catch { /* private window */ }
}

export const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
export const wait = ms => new Promise(r => setTimeout(r, calm() ? 0 : ms));

/** A dialog that closes with Escape or its own buttons. */
export function dialog(...kids) {
  const d = h('dialog', { onclose: () => d.remove() }, ...kids);
  document.body.append(d);
  d.showModal();
  return d;
}

/** How long ago something was. */
export function ago(t) {
  const s = (Date.now() - new Date(t)) / 1000;
  return s < 60 ? 'just now' : s < 3600 ? `${Math.floor(s / 60)} min ago` : s < 86400 ? `${Math.floor(s / 3600)} h ago` : new Date(t).toLocaleDateString(undefined, { dateStyle: 'medium' });
}
