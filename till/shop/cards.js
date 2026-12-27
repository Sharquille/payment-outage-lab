'use strict';
{
  // A real shop lets you type here. In the lab, you pick a test card.
  const form = document.getElementById('pay');
  document.getElementById('cards').addEventListener('click', e => {
    const { number } = e.target.dataset;
    if (!number) return;
    form.elements.number.value = number.match(/\d{4}/g).join(' ');
    form.elements.expires.value = '12/29';
    form.elements.code.value = '123';
    document.getElementById('send').disabled = false;
  });
}
