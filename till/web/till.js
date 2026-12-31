'use strict';
{
  const byId = id => document.getElementById(id);
  const cards = [...document.querySelectorAll('[data-card]')];
  let step, amount, pin, card, timer;

  function show(name, label, big, hint) {
    step = name;
    byId('screen').className = 'screen ' + name;
    byId('label').textContent = label;
    byId('big').textContent = big;
    byId('hint').textContent = hint;
    for (const c of cards) {
      c.disabled = step !== 'amount' || amount === 0;
      c.classList.toggle('used', c.dataset.card === card);
    }
  }
  function askAmount() {
    show('amount', 'Amount', money(amount), amount ? 'Now tap a card' : 'Type an amount, then tap a card');
  }
  function start() {
    amount = 0;
    pin = '';
    card = null;
    askAmount();
  }
  function askPIN() {
    show('pin', `PIN for ${money(amount)}`, '●'.repeat(pin.length) + '○'.repeat(4 - pin.length),
      pin.length === 4 ? 'Press OK' : 'Type the PIN: 1234');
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
    const body = JSON.stringify({ card, pin, cents: amount });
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
    if (/^\d$/.test(key) && pin.length < 4) pin += key;
    if (key === 'Backspace') pin = pin.slice(0, -1);
    return key === 'Enter' && pin.length === 4 ? pay() : askPIN();
  }

  byId('keys').addEventListener('click', e => {
    const key = e.target.closest('button');
    if (key) press(key.dataset.key || key.textContent);
  });
  document.addEventListener('keydown', e => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    // Enter and Space already press the button that has the focus.
    if (e.key === 'Enter' && e.target.closest('button, a')) return;
    if (/^(\d|Enter|Escape|Backspace)$/.test(e.key)) press(e.key);
  });
  for (const c of cards) {
    c.addEventListener('click', () => {
      card = c.dataset.card;
      askPIN();
      byId('go').focus();
    });
  }
  byId('syncnow').addEventListener('click', async () => {
    byId('syncnow').disabled = true;
    byId('steps').replaceChildren('Synchronizing');
    let steps;
    try {
      steps = await (await fetch('api/sync', { method: 'POST' })).json();
    } catch {
      steps = [{ text: 'The card terminal did not answer' }];
    }
    byId('steps').replaceChildren(...steps.map(step => {
      const line = document.createElement('li');
      line.textContent = step.text;
      line.className = step.ok ? '' : 'bad';
      return line;
    }));
    byId('syncnow').disabled = false;
  });
  start();
}
