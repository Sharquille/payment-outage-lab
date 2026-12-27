'use strict';
{
  const day = new Date();
  day.setDate(day.getDate() + 2);
  const name = day.toLocaleDateString('en-US', { weekday: 'long' });
  document.getElementById('delivery').textContent = `Order now, and it arrives on ${name}.`;
}
