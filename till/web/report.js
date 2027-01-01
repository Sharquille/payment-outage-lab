'use strict';
{
  const names = {
    approved: 'Paid', declined: 'Declined', cancelled: 'Reversed', offline: 'Refused', asked: 'In progress',
    'to send': 'Waiting to be sent', 'to cancel': 'Waiting to be reversed', 'not paid': 'Not paid',
    stuck: "Can't be sent",
  };
  const looks = { approved: 'good', 'to send': 'wait', 'to cancel': 'wait', asked: 'wait', 'not paid': 'bad', stuck: 'bad' };
  const steps = {
    asked: () => 'Asked for approval',
    'to send': () => 'No line. The card approved it, and the sale was saved on this card terminal',
    'to cancel': () => 'No clear answer. A reversal was saved',
    approved: () => 'The bank approved it',
    declined: s => `Declined: ${why(s)}`,
    offline: s => `No line, and refused: ${why(s)}`,
    cancelled: () => 'Reversed. If the bank had taken the money, it gave it back',
    'not paid': s => `The bank refused the offline sale: ${why(s)}. The store lost this money`,
    stuck: () => "The payment processor can't open the offline sale, because its key has changed. Counted as lost, and still tried again",
  };
  const time = at => new Date(at).toLocaleTimeString([], { hour12: false });
  const open = new Set();
  let shown = '';

  function add(parent, tag, text, look) {
    const e = parent.appendChild(document.createElement(tag));
    if (text) e.textContent = text;
    if (look) e.className = look;
    return e;
  }

  function row(sale) {
    const box = document.createElement('details');
    box.open = open.has(sale.id);
    box.addEventListener('toggle', () => (box.open ? open.add(sale.id) : open.delete(sale.id)));
    const top = add(box, 'summary');
    add(top, 'time', time(sale.since));
    add(top, 'b', money(sale.cents));
    add(top, 'span', sale.last4 ? `•••• ${sale.last4}` : '');
    add(top, 'strong', names[sale.state] || sale.state, looks[sale.state]);
    const list = add(box, 'ol');
    for (const step of sale.steps) {
      const line = add(list, 'li');
      add(line, 'time', time(step.at));
      add(line, 'span', steps[step.state] ? steps[step.state](sale) : step.state);
    }
    add(box, 'p', `Sale ID ${sale.id}` + (sale.approval ? `. Auth ID ${sale.approval}` : ''));
    return box;
  }

  const total = (sales, ...states) => money(sales.filter(s => states.includes(s.state)).reduce((sum, s) => sum + s.cents, 0));

  watch('api/sales', sales => {
    const now = JSON.stringify(sales);
    if (now === shown) return; // leaves the reader's place alone
    shown = now;
    document.getElementById('paid').textContent = total(sales, 'approved');
    document.getElementById('waiting').textContent = total(sales, 'to send');
    document.getElementById('lost').textContent = total(sales, 'not paid', 'stuck');
    document.getElementById('empty').hidden = sales.length > 0;
    document.getElementById('list').replaceChildren(...sales.map(row));
  });
}
