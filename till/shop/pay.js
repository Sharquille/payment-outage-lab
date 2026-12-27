'use strict';
{
  const answer = document.getElementById('answer');
  const send = document.getElementById('send');
  const tell = (look, text) => { answer.className = look; answer.textContent = text; };
  const thanks = ['good', 'Paid. Thank you, your order is on its way.'];
  const endings = { approved: thanks, saved: thanks, unknown: ['wait', 'The bank did not answer in time. Please do not pay again yet.'] };

  document.getElementById('pay').addEventListener('submit', async e => {
    e.preventDefault();
    const card = Object.fromEntries(new FormData(e.target));
    send.disabled = true;
    tell('wait', 'One moment. We are asking your bank.');
    try {
      const reply = await fetch('pay', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(card) });
      if (!reply.ok) throw new Error(await reply.text());
      const { status } = await reply.json();
      tell(...endings[status] ?? ['bad', 'Your bank said no. You have not been charged.']);
    } catch {
      tell('bad', 'Something went wrong. Please try again later.');
    }
    send.disabled = false;
  });
}
