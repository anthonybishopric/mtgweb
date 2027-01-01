// Runs the computer opponent off the page's thread. Go calls aiReady when it is
// up; until then, positions wait.
importScripts('/wasm_exec.js');
let ready = false;
const queue = [];

function decide({ op, id, data, view, budget }) {
  if (op) {
    const out = (op === 'learn' || op === 'find' ? aiFind : aiDraft)(op, JSON.stringify(data));
    postMessage(typeof out === 'string' ? { id, result: JSON.parse(out) } : { id, error: out.error });
    return;
  }
  const out = aiDecide(JSON.stringify(view), budget);
  if (typeof out === 'string') postMessage({ seq: view.decision.seq, answer: JSON.parse(out) });
  else postMessage({ seq: view.decision.seq, error: out.error });
}
self.aiReady = () => { ready = true; queue.splice(0).forEach(decide); };
onmessage = e => { if (ready) decide(e.data); else queue.push(e.data); };

const go = new Go();
WebAssembly.instantiateStreaming(fetch('/ai.wasm'), go.importObject)
  .then(r => go.run(r.instance))
  .catch(e => postMessage({ error: 'The computer opponent could not be loaded: ' + e.message, fatal: true }));
