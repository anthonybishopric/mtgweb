// Looking around a table with several opponents. Their boards stand side by side
// like the walls of a room, and one is in front of you: dragging turns your head.
import { calm } from './util.js';

const wrap = (d, n) => d - n * Math.round(d / n); // the short way around
const mod = (i, n) => ((i % n) + n) % n;

/**
 * Turns the boards in a box. `boards` are elements that lie on top of one another,
 * in the order they sit. onTurn is told how far each is from the middle while the
 * view moves, where 0 is in front, and onRest when it comes to rest.
 */
export function gaze(box, { onTurn, onRest, onGrab }) {
  let boards = [];
  let at = 0, goal = 0, speed = 0; // counted in boards; speed is per second
  let frame = 0, last = 0;

  function draw() {
    const n = boards.length;
    const moving = Math.abs(at - Math.round(at)) > 1e-4;
    box.classList.toggle('turning', moving);
    const off = boards.map((_, i) => wrap(i - at, n));
    boards.forEach((b, i) => {
      const d = off[i], away = Math.abs(d) > 0.999;
      b.style.visibility = away ? 'hidden' : '';
      b.inert = Math.abs(d) > 0.5;
      b.style.transformOrigin = `${d > 0 ? 0 : 100}% 50%`;
      b.style.transform = Math.abs(d) < 1e-4 ? '' : `translateX(${d * 100}%) rotateY(${-Math.max(-1, Math.min(1, d)) * 38}deg)`;
      b.style.opacity = moving ? 1 - 0.45 * Math.min(1, Math.abs(d)) : '';
    });
    onTurn(off);
  }

  function rest() {
    cancelAnimationFrame(frame);
    frame = 0;
    speed = 0;
    at = goal = mod(Math.round(goal), boards.length || 1);
    draw();
    onRest();
  }

  // A spring without bounce, which carries on at the speed of the finger.
  function step(now) {
    const dt = Math.min(0.032, (now - last) / 1000 || 0.016), k = 190;
    last = now;
    speed += (k * (goal - at) - 2 * Math.sqrt(k) * speed) * dt;
    at += speed * dt;
    if (Math.abs(goal - at) < 0.0015 && Math.abs(speed) < 0.02) { rest(); return; }
    draw();
    frame = requestAnimationFrame(step);
  }
  function glide(to) {
    goal = to;
    if (calm()) { rest(); return; }
    cancelAnimationFrame(frame);
    last = performance.now();
    frame = requestAnimationFrame(step);
  }
  const turn = by => { if (boards.length > 1) glide(Math.round(frame ? goal : at) + by); };

  /** Lets a finger or mouse on an element turn the view, except where skip says otherwise. */
  function hold(el, skip = () => false) {
    let drag = null, dragged = false;
    el.addEventListener('pointerdown', e => {
      dragged = false;
      drag = boards.length > 1 && e.isPrimary && !e.button && !skip(e) ? { id: e.pointerId, x: e.clientX, y: e.clientY, at: 0, v: 0, t: e.timeStamp, px: e.clientX } : null;
    });
    el.addEventListener('pointermove', e => {
      if (!drag || e.pointerId !== drag.id) return;
      const dx = e.clientX - drag.x, w = box.clientWidth || 1;
      if (!drag.on) {
        if (Math.abs(dx) < 9 || Math.abs(dx) < Math.abs(e.clientY - drag.y)) return;
        drag.on = dragged = true;
        cancelAnimationFrame(frame);
        frame = 0;
        drag.x = e.clientX; // so that it does not jump
        drag.at = at;
        drag.home = Math.round(at);
        el.setPointerCapture(e.pointerId);
        onGrab();
      }
      const dt = e.timeStamp - drag.t;
      if (dt > 0) { drag.v = 0.6 * drag.v + 0.4 * ((drag.px - e.clientX) / w / dt * 1000); drag.t = e.timeStamp; drag.px = e.clientX; }
      at = drag.at - (e.clientX - drag.x) / w;
      draw();
    });
    const drop = e => {
      if (!drag || e.pointerId !== drag.id) return;
      const d = drag;
      drag = null;
      if (!d.on) return;
      speed = e.timeStamp - d.t > 90 ? 0 : d.v; // it had stopped before it was lifted
      const to = Math.round(at + speed * 0.22);
      glide(Math.max(d.home - 1, Math.min(d.home + 1, to)));
    };
    el.addEventListener('pointerup', drop);
    el.addEventListener('pointercancel', drop);
    el.addEventListener('click', e => { if (dragged && e.detail) { dragged = false; e.preventDefault(); e.stopImmediatePropagation(); } }, true);
    el.addEventListener('dragstart', e => { if (boards.length > 1) e.preventDefault(); });
    // Two fingers on a trackpad: one opponent for each swipe, however long it rolls on.
    let sum = 0, quiet = null, done = false;
    el.addEventListener('wheel', e => {
      if (boards.length < 2 || skip(e) || Math.abs(e.deltaX) <= Math.abs(e.deltaY)) return;
      e.preventDefault();
      clearTimeout(quiet);
      quiet = setTimeout(() => { sum = 0; done = false; }, 140);
      sum += e.deltaX;
      if (!done && Math.abs(sum) > 40) { done = true; onGrab(); turn(Math.sign(sum)); }
    }, { passive: false });
  }

  return {
    hold, turn,
    /** Changes who sits there, keeping the one in front if they stay. */
    seat(l) {
      const front = boards[mod(Math.round(goal), boards.length || 1)];
      boards = l;
      cancelAnimationFrame(frame);
      goal = Math.max(0, l.indexOf(front));
      rest();
    },
    /** The one in front, or that will be once the view is at rest. */
    front: () => mod(Math.round(frame ? goal : at), boards.length || 1),
    moving: () => box.classList.contains('turning'),
    look(i) { if (i >= 0 && boards.length > 1) { const from = frame ? goal : at; const d = wrap(i - from, boards.length); if (Math.abs(d) > 1e-4) glide(from + d); } },
    stop: () => cancelAnimationFrame(frame),
  };
}
