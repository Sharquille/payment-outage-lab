'use strict';
{
  const byId = id => document.getElementById(id);
  const cards = [...document.querySelectorAll('[data-card]')];
  let step, amount, pin, card, tap, timer;

  function show(name, label, big, hint) {
    step = name;
    byId('screen').className = 'screen ' + name;
    byId('label').textContent = label;
    byId('big').textContent = big;
    byId('hint').textContent = hint;
    byId('ways').hidden = step !== 'way';
    for (const c of cards) {
      c.disabled = step !== 'amount';
      c.classList.toggle('used', c.dataset.card === card);
    }
  }
  function askAmount() {
    show('amount', 'Amount', money(amount), amount ? 'Now pick a card' : 'Type an amount, then pick a card');
  }
  function start() {
    amount = 0;
    pin = '';
    card = null;
    tap = false;
    askAmount();
  }
  // Only a card terminal that takes taps has to ask.
  function askWay() {
    if (!tapCents) return askPIN();
    show('way', 'Pay with the card', money(amount), 'Hold it on the reader, or put it in');
    byId('ways').firstChild.focus();
  }
  function askPIN(why = 'Type the PIN: 1234') {
    show('pin', `PIN for ${money(amount)}`, '●'.repeat(pin.length) + '○'.repeat(4 - pin.length),
      pin.length === 4 ? 'Press OK' : why);
  }

  // What the cashier needs to know: may the customer leave with the goods?
  const endings = {
    approved: ['good', 'Approved', () => 'Paid. Hand over the goods.'],
    saved: ['good', 'Approved offline', () => 'Saved on this card terminal. It will be sent when the line is back.'],
    declined: ['bad', 'Declined', r => why(r)],
    offline: ['bad', 'Not possible now', r => why(r)],
    cancelled: ['bad', 'Cancelled', () => 'No answer in time. The customer has not been charged.'],
    unknown: ['wait', 'No answer', () => 'Do not hand over the goods. If money was taken, it will be given back.'],
  };

  async function pay() {
    const began = Date.now();
    show('busy', money(amount), 'One moment', 'Asking the bank');
    timer = setInterval(() => {
      byId('hint').textContent = `Still waiting, ${Math.round((Date.now() - began) / 1000)} seconds`;
    }, 1000);
    const body = JSON.stringify({ card, pin, cents: amount, tap });
    pin = '';
    let ending, result;
    try {
      const reply = await fetch('api/sales', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body });
      if (!reply.ok) throw new Error(await reply.text());
      result = await reply.json();
      ending = endings[result.status];
    } catch {
      ending = ['wait', 'Something went wrong', () => 'Look at the report before trying again.'];
    }
    clearInterval(timer);
    const [look, title, hint] = ending;
    show('done', result ? `${money(amount)}, sale ${result.id}` : money(amount), title, hint(result));
    byId('screen').classList.add(look);
    byId('go').focus();
  }

  function press(key) {
    if (step === 'busy') return;
    if (step === 'done') return key === 'Enter' || key === 'Escape' ? start() : undefined;
    if (key === 'Escape') return start();
    if (step === 'amount') {
      if (/^\d$/.test(key) && amount < 100000) amount = amount * 10 + Number(key);
      if (key === 'Backspace') amount = Math.floor(amount / 10);
      return askAmount();
    }
    if (step === 'way') return;
    if (/^\d$/.test(key) && pin.length < 4) pin += key;
    if (key === 'Backspace') pin = pin.slice(0, -1);
    return key === 'Enter' && pin.length === 4 ? pay() : askPIN();
  }

  byId('keys').addEventListener('click', e => {
    const key = e.target.closest('button');
    if (key) press(key.dataset.key || key.textContent);
  });
  byId('ways').addEventListener('click', e => {
    if (!e.target.dataset.way) return;
    tap = e.target.dataset.way === 'tap' && amount <= tapCents;
    if (tap) return pay();
    askPIN(e.target.dataset.way === 'tap' ? `Over ${money(tapCents)}, a tap isn't enough. The card is in the reader now. Type the PIN: 1234` : undefined);
    byId('go').focus();
  });
  document.addEventListener('keydown', e => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    // Enter and Space already press the button that has the focus.
    if (e.key === 'Enter' && e.target.closest('button, a')) return;
    if (/^(\d|Enter|Escape|Backspace)$/.test(e.key)) press(e.key);
  });
  for (const c of cards) {
    // The pocket of the wallet tells what the card can do.
    const tell = () => { byId('pocket').textContent = c.querySelector('small').textContent; };
    c.addEventListener('pointerenter', tell);
    c.addEventListener('focus', tell);
    c.addEventListener('click', () => {
      if (amount === 0) {
        byId('hint').textContent = 'First type an amount. Then pick the card';
        return;
      }
      card = c.dataset.card;
      byId('go').focus();
      askWay();
    });
  }
  byId('fetch').addEventListener('click', async () => {
    byId('fetch').disabled = true;
    byId('fetched').textContent = 'Asking for new settings';
    let said;
    try {
      said = await (await fetch('api/settings', { method: 'POST' })).json();
    } catch {
      said = { text: 'The card terminal did not answer' };
    }
    byId('fetched').textContent = said.text;
    byId('fetched').className = said.ok ? '' : 'bad';
    byId('fetch').disabled = false;
  });
  start();
}
