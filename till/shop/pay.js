'use strict';
{
  const answer = document.getElementById('answer');
  const send = document.getElementById('send');
  const tell = (look, text) => { answer.className = look; answer.textContent = text; };
  const thanks = ['good', 'Paid. Thank you, your order is on its way.'];
  const phone = document.getElementById('phone');
  const endings = {
    approved: thanks,
    unknown: ['wait', 'The bank did not answer in time. Please do not pay again yet.'],
    offline: ['bad', 'We cannot reach your bank. You have not been charged.'],
  };

  // The customer answers in the bank's app, on the phone.
  const ask = () => new Promise(answered => {
    phone.hidden = false;
    document.getElementById('yes').onclick = () => answered(true);
    document.getElementById('no').onclick = () => answered(false);
    document.getElementById('yes').focus();
  });
  async function order(card) {
    const reply = await fetch('pay', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(card) });
    if (!reply.ok) throw new Error(await reply.text());
    return (await reply.json()).status;
  }

  document.getElementById('pay').addEventListener('submit', async e => {
    e.preventDefault();
    const card = Object.fromEntries(new FormData(e.target));
    send.disabled = true;
    tell('wait', 'One moment. We are asking your bank.');
    try {
      let status = await order(card);
      if (status === 'confirm') {
        tell('wait', 'Please look at your phone. Your bank wants to know that it is you.');
        const yes = await ask();
        phone.hidden = true;
        if (yes) {
          tell('wait', 'Thank you. We are asking your bank.');
          status = await order({ ...card, confirmed: true });
        }
      }
      tell(...status === 'confirm' ? ['bad', 'You said no. You have not been charged.'] : endings[status] ?? ['bad', 'Your bank said no. You have not been charged.']);
    } catch {
      tell('bad', 'Something went wrong. Please try again later.');
    }
    send.disabled = false;
  });
}
