// The connection of a game to the server, which mends itself.

/**
 * Connects to a path. onMessage gets what the server says, and onLost is told when the
 * connection is gone, before the next try.
 */
export function wire(path, { onMessage, onLost }) {
  let ws, closed = false, retry = 500;
  let deaf = null, again = null; // timers: until a silent connection is given up, and until the next try
  // The person's last answer, until the server shows what came of it. If the
  // connection breaks before that, it is given again on the next one.
  let pending = null;

  function connect() {
    clearTimeout(again);
    again = null;
    ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}${path}`);
    ws.onmessage = e => {
      retry = 500;
      clearTimeout(deaf);
      deaf = null;
      const m = JSON.parse(e.data);
      if (m.t !== 'here') onMessage(m);
    };
    ws.onclose = lost;
  }

  function lost() {
    if (closed) return;
    ws.onclose = ws.onmessage = null;
    ws.close(); // which can take long to notice that nobody is there
    clearTimeout(deaf);
    deaf = null;
    onLost();
    again = setTimeout(connect, retry);
    retry = Math.min(retry * 2, 8000);
  }

  /** Sends a message and expects to hear something back. It reports whether there was a connection. */
  function send(m) {
    if (ws.readyState !== 1) return false;
    ws.send(JSON.stringify(m));
    deaf ??= setTimeout(lost, 8000);
    return true;
  }
  const insist = m => { pending = { m, on: send(m) ? ws : null }; };

  // Looks after the connection while somebody thinks, and as soon as they return to the page.
  const check = () => {
    if (closed || document.hidden) return;
    if (again) connect(); else send({ t: 'here' });
  };
  const pulse = setInterval(check, 20000);
  document.addEventListener('visibilitychange', check);
  addEventListener('online', check);

  return {
    connect, send, insist,
    /** Is told the decision that a view asks for. It reports whether the last answer did not arrive, and gives it again then. */
    missed(decision) {
      const { m, on } = pending || {};
      if (m && on !== ws && (m.t === 'concede' || decision?.seq === m.seq)) { insist(m); return true; }
      pending = null;
      return false;
    },
    get closed() { return closed; },
    close() {
      closed = true;
      clearTimeout(deaf);
      clearTimeout(again);
      clearInterval(pulse);
      document.removeEventListener('visibilitychange', check);
      removeEventListener('online', check);
      ws?.close();
    },
  };
}
