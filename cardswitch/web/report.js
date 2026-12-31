'use strict';
const byId = id => document.getElementById(id);
const money = cents => (cents / 100).toLocaleString('en-US', { style: 'currency', currency: 'USD' });
const types = { '0200': 'Sale', '0220': 'Saved sale', '0420': 'Cancel' };
const codes = {
  '00': 'approved', '05': 'no reason given', '12': 'already cancelled', '14': 'unknown card', '41': 'reported lost', '43': 'reported stolen',
  '51': 'not enough money', '54': 'card has expired', '55': 'wrong PIN', '57': 'not allowed for this card', '61': 'over the limit', '63': 'security check failed',
  '75': 'PIN blocked', '91': 'bank unavailable', '92': 'no route for this card', '94': 'sale ID already used',
};
const banks = { 'our-bank': 'Our bank', 'harbour-bank': 'Harbour Bank' };
const kinds = [['on-us', 'Ours', 'Ours'], ['them-on-us', 'Ours', 'Harbour Bank'], ['us-on-them', 'Harbour Bank', 'Ours']];
let state = { journal: [], totals: {}, banks: {} };

function row(cells) {
  const line = document.createElement('tr');
  for (const [text, look = ''] of cells) {
    const cell = document.createElement('td');
    cell.textContent = text;
    cell.className = look;
    line.append(cell);
  }
  return line;
}

function show() {
  byId('lines').replaceChildren(...Object.entries(state.banks).filter(([, up]) => !up).map(([bank]) => {
    const note = document.createElement('span');
    note.className = 'down';
    note.textContent = `No line to ${banks[bank] || bank}`;
    return note;
  }));
  byId('totals').tBodies[0].replaceChildren(...kinds.map(([kind, shop, card]) => {
    const t = state.totals[kind] || { approved: 0, declined: 0, cents: 0 };
    return row([[kind], [shop], [card], [t.approved, 'n'], [t.declined, 'n'], [money(t.cents), 'n']]);
  }));
  const kind = byId('kind').value, code = byId('code').value.trim(), find = byId('find').value.trim().toUpperCase().replace('$', '');
  const rows = state.journal.filter(e => (!kind || e.kind === kind) && (!code || e.code === code) &&
    (!find || e.sale.includes(find) || e.card.endsWith(find) || (e.cents / 100).toFixed(2) === find)).reverse();
  byId('journal').tBodies[0].replaceChildren(...rows.map(e => row([
    [new Date(e.time).toLocaleTimeString('en-GB')], [`${e.type} ${types[e.type] || ''}`], [e.kind || 'none'], [e.card], [e.cents ? money(e.cents) : '', 'n'],
    [e.code ? `${e.code} ${codes[e.code] || ''}` : 'no answer', e.code === '00' ? 'good' : 'bad'],
    [e.approval], [e.sale], [e.trace], [`${e.terminal}\n${e.shop}`, 'two'], [banks[e.bank] || 'nobody'],
  ])));
  byId('none').hidden = rows.length > 0;
}

let said = ''; // what the switch said last
async function refresh() {
  try {
    const now = await (await fetch('api/journal', { signal: AbortSignal.timeout(10000) })).text();
    if (now === said) return;
    state = JSON.parse(now);
    said = now;
    show();
  } catch {
    said = '';
    byId('lines').textContent = 'The switch has stopped';
  }
}
// follow asks again and again, but not for a page that nobody is looking at.
async function follow() {
  if (!document.hidden) await refresh();
  setTimeout(follow, 2000);
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
byId('filters').addEventListener('input', show);
byId('filters').addEventListener('submit', e => e.preventDefault());
follow();
