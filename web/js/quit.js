// Ways out of games, drafts and lobbies: for oneself, or for everybody in them.
import { h, api, btn, dialog } from './util.js';

const names = l => new Intl.ListFormat('en').format(l);

/** Asks which of some things to do, each a text and what it does. Resolves to whether one was done. */
function choose(title, text, ways, keep) {
  return new Promise(done => {
    const d = dialog(h('div.quit', null, h('h2', null, title), h('p', null, text), h('div.buttons', null,
      ...ways.map(([name, f]) => btn(name, async () => { await f(); done(true); d.close(); })), btn(keep, () => d.close(), '.main'))));
    d.addEventListener('close', () => done(false));
  });
}

/** Cancels a game. foes are the people in it, if any. */
export const quitGame = (id, foes) => choose('Cancel this game?', foes.length ? `It ends for ${names(foes)} too, and nobody wins.` : 'It ends without a winner and cannot be brought back.',
  [['Cancel the game', () => api(`game/${id}/cancel`, {})]], 'Keep playing');

/** Leaves a draft with others or its tournament, or cancels it. */
export const quitPod = (id, others, stage) => {
  const all = ['Cancel it for everybody', () => api('pod/' + id, { cancel: true })], drafts = stage === 'draft';
  if (!others.length) return choose('Cancel this draft?', drafts ? 'You lose the cards you have picked.' : 'The tournament ends. Your deck stays under past drafts.', [['Cancel the draft', all[1]]], 'Keep it');
  return choose('Leave or cancel?', `If you leave, the computer takes over for you and ${names(others)} can go on. If you cancel, it ends for everybody${drafts ? ', and the cards picked so far are lost' : ', and all keep their decks'}.`,
    [['Leave', () => api('pod/' + id, { leave: true })], all], 'Stay');
};

/** Leaves a lobby or closes it. */
export const quitLobby = (code, others, inn) => {
  const leave = () => api(`lobby/${code}/leave`, {});
  if (!others.length) return choose('Close this lobby?', `Nobody else is in it. ${inn ? 'Your event stays, so you can invite friends again or play it with the computer.' : 'Keep its link: opening that is the way to reopen it.'}`, [['Close it', leave]], 'Keep it');
  return choose('Leave or close?', `If you leave, ${names(others)} can go on without you. If you close it, ${inn ? 'its link stops working, and guests from other adventures get back what they paid' : 'it ends for everybody, until somebody opens its link and reopens it'}.`,
    [['Leave', leave], ['Close it for everybody', () => api('lobby/' + code, { close: true })]], 'Stay');
};

/** Ends a draft of one's own. */
export const quitEvent = (id, stage) => choose('Cancel this event?', stage === 'draft' ? 'You lose the cards you have picked.' : 'No more matches are played in it. If you built a deck, it stays under past drafts.',
  [['Cancel the event', () => api(`event/${id}/drop`, {})]], 'Keep it');

/** Something to go back to, with a button to end it. */
export const withQuit = (button, name, quit, after) => h('div.kept', null, button, h('button.quiet.end', { type: 'button', title: 'Cancel', 'aria-label': `Cancel ${name}`, onclick: async () => { if (await quit()) after(); } }, '×'));
