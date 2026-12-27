'use strict';
{
  const offers = ['Free delivery on every order', 'New: beans from Colombia', 'Tell a friend, and you both save $5'];
  let next = 0;
  const show = () => { document.getElementById('offer').textContent = offers[next++ % offers.length]; };
  show();
  setInterval(show, 6000);
}
