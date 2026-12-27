'use strict';
const money = cents => (cents / 100).toLocaleString('en-US', { style: 'currency', currency: 'USD' });

// What the bank's response codes mean.
const codes = {
  '12': 'the sale was already cancelled', '14': 'unknown card', '51': 'not enough money', '55': 'wrong PIN',
  '63': 'security check failed', '75': 'PIN blocked', '94': 'sale ID already used',
};
const why = s => s.reason || (codes[s.code] ? `${codes[s.code]} (code ${s.code})` : s.code ? `code ${s.code}` : '');

// watch asks the checkout again and again, and says so if it stops answering.
function watch(path, show) {
  const light = document.getElementById('light');
  const again = async () => {
    try {
      const reply = await fetch(path);
      if (!reply.ok) throw new Error(reply.status);
      show(await reply.json());
    } catch {
      light.textContent = 'The till program has stopped';
      light.className = 'off';
    }
    setTimeout(again, 1000);
  };
  again();
}

watch('api/status', s => {
  const light = document.getElementById('light');
  const waiting = s.waiting_cents ? `, ${money(s.waiting_cents)} waiting to be sent` : '';
  const text = (s.online ? 'Online' : 'No line to the bank') + waiting;
  if (light.textContent !== text) light.textContent = text; // screen readers say every change
  light.className = s.online ? 'on' : 'off';
  const sync = document.getElementById('sync');
  if (sync) sync.hidden = !s.can_sync;
});
