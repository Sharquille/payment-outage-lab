'use strict';
// The drills page shows this one in a frame, among its tools, and gives it the height that it needs.
if (window.top !== window) {
  document.documentElement.classList.add('framed');
  new ResizeObserver(() => parent.postMessage({ height: document.body.offsetHeight }, '*')).observe(document.body);
}
const money = cents => (cents / 100).toLocaleString('en-US', { style: 'currency', currency: 'USD' });

// What the bank's response codes mean.
const codes = {
  '05': 'do not honor', '12': 'invalid transaction', '14': 'invalid card number', '41': 'lost card', '43': 'stolen card',
  '51': 'insufficient funds', '54': 'expired card', '55': 'incorrect PIN', '57': 'not permitted to this card', '58': 'not permitted to this sender',
  '61': 'exceeds amount limit', '63': 'security violation', '65': 'the bank wants the customer checked first', '75': 'too many PIN tries',
  '91': 'the issuing bank can\'t be reached', '92': 'no route to the issuer', '94': 'duplicate transaction',
};
const why = s => s.reason || (codes[s.code] ? `${codes[s.code]} (code ${s.code})` : s.code ? `code ${s.code}` : '');

// tapCents is the largest amount that a customer may tap. 0 means that nobody can.
let tapCents = 0;

// watch asks the checkout again and again, and says so if it stops answering. It
// waits while nobody is looking at the page.
function watch(path, show) {
  const light = document.getElementById('light');
  let timer;
  const again = async () => {
    clearTimeout(timer);
    if (document.hidden) return;
    try {
      const reply = await fetch(path, { signal: AbortSignal.timeout(10000) });
      if (!reply.ok) throw new Error(reply.status);
      show(await reply.json());
    } catch {
      light.textContent = 'The card terminal program has stopped';
      light.className = 'off';
    }
    clearTimeout(timer);
    timer = setTimeout(again, 1000);
  };
  document.addEventListener('visibilitychange', again);
  again();
}

watch('api/status', s => {
  const light = document.getElementById('light');
  const waiting = s.waiting_cents ? `, ${money(s.waiting_cents)} waiting to be sent` : '';
  const text = (s.online ? 'Online' : 'No line to the bank') + waiting;
  if (light.textContent !== text) light.textContent = text; // screen readers say every change
  light.className = s.online ? 'on' : 'off';
  tapCents = s.tap_cents;
  const settings = document.getElementById('settings');
  if (settings) settings.hidden = !s.has_settings;
});
