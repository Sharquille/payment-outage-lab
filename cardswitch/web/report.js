'use strict';
// The drills page shows this one in a frame, among its tools, and gives it the height that it needs.
if (window.top !== window) {
  document.documentElement.classList.add('framed');
  new ResizeObserver(() => parent.postMessage({ height: document.body.offsetHeight }, '*')).observe(document.body);
}
const byId = id => document.getElementById(id);
const money = cents => (cents / 100).toLocaleString('en-US', { style: 'currency', currency: 'USD' });
const types = { '0100': 'Authorization', '0200': 'Sale', '0220': 'Offline sale', '0420': 'Reversal' };
const codes = {
  '00': 'approved', '05': 'do not honor', '12': 'invalid transaction', '14': 'invalid card number', '41': 'lost card', '43': 'stolen card',
  '51': 'insufficient funds', '54': 'expired card', '55': 'incorrect PIN', '57': 'not permitted to this card', '58': 'not permitted to this sender', '61': 'exceeds amount limit', '63': 'security violation', '65': 'customer not checked',
  '75': 'too many PIN tries', '91': 'issuer unavailable', '92': 'no route to the issuer', '94': 'duplicate transaction',
};
const banks = { 'our-bank': 'Our bank', 'harbour-bank': 'Harbour Bank' };
const kinds = [['on-us', 'Our bank', 'Our bank'], ['them-on-us', 'Harbour Bank', 'Our bank'], ['us-on-them', 'Our bank', 'Harbour Bank']];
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
  byId('totals').tBodies[0].replaceChildren(...kinds.map(([kind, issuer, acquirer]) => {
    const t = state.totals[kind] || { approved: 0, declined: 0, cents: 0 };
    return row([[kind], [issuer], [acquirer], [t.approved, 'n'], [t.declined, 'n'], [money(t.cents), 'n']]);
  }));
  // A short list needs no totals and no search.
  byId('totals').hidden = state.journal.length < 2;
  byId('filters').hidden = state.journal.length < 6;
  const kind = byId('kind').value, code = byId('code').value.trim(), find = byId('find').value.trim().toUpperCase().replace('$', '');
  const rows = state.journal.filter(e => (!kind || e.kind === kind) && (!code || e.code === code) &&
    (!find || e.sale.includes(find) || e.card.endsWith(find) || (e.cents / 100).toFixed(2) === find)).reverse();
  byId('journal').tBodies[0].replaceChildren(...rows.map(e => row([
    [`${new Date(e.time).toLocaleTimeString('en-GB')}\n${e.type} ${types[e.type] || ''}`], [`${e.card}\n${[e.kind, `to ${banks[e.bank] || 'nobody'}`].filter(Boolean).join(', ')}`],
    [e.cents ? money(e.cents) : '', 'n'], [e.code ? `${e.code}\n${codes[e.code] || ''}` : 'no answer', e.code === '00' ? 'good' : 'bad'],
    [e.approval], [`${e.sale}\nSTAN ${e.trace}`], [`${e.terminal}\n${e.shop}`],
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
