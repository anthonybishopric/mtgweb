// What the browser works out by itself: advice on drafts, and searches among one's own
// cards. It is the server's own code, in a worker.
let worker = null, asked = 0;
const waiting = new Map();

export function think(op, data) {
  if (!worker) {
    worker = new Worker('/js/ai-worker.js');
    worker.onmessage = ({ data: m }) => {
      const [ok, no] = waiting.get(m.id) || [];
      waiting.delete(m.id);
      if (m.fatal) { waiting.forEach(([, n]) => n(new Error(m.error))); waiting.clear(); worker = null; known.clear(); } else if (m.error) no?.(new Error(m.error)); else ok?.(m.result);
    };
  }
  const id = ++asked;
  worker.postMessage({ op, id, data });
  return new Promise((ok, no) => waiting.set(id, [ok, no]));
}

const known = new Set(); // the cards that the worker has read
let named = false; // and it has the names of the sets

/** Which of these cards match a search as on Scryfall. Only cards that are new here are asked of the server. */
export async function findAmong(q, names, api) {
  const fresh = names.filter(n => !known.has(n));
  for (let i = 0; i < fresh.length; i += 800) {
    const part = fresh.slice(i, i + 800), got = await api('sources', { names: part, sets: !named });
    await think('learn', got);
    named = true;
    part.forEach(n => known.add(n));
  }
  return think('find', { q, names });
}
