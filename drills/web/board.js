'use strict';
const byId = id => document.getElementById(id);
let state; // what the lab said last
let said = ''; // the same, as it came
let asked = 0;
let shown = 0; // when the lesson or case on the page began
let at = 0; // its open task
let taken = false; // the learner has answered the phone, and is at work
let home = false; // the list is open instead
let record = false; // the learner's own page is open instead
let everything = false; // the learner wants all the tools of this case, not only those of the task
let inTerminal = false; // the learner has opened one from here
const changeRecord = 'Why: \nWhat changed: \nEffect on security: \nApproved by: \nHow it was tested, security too: \nHow to get back to a safe state: ';

// goesIn says where a command is typed. The page shows it as a label, see
// style.css.
const goesIn = [
  ['terminal', /^(\.\.\/scripts\/|(cat|cd|cp|diff|docker|grep|ls|lsof|nano|nc|nft|openssl|ps|sha256sum|ssh|tail|wget) )/],
  ['wireshark', /^(card|http|icmp|json|tcp|tls)($|\.)/],
  ['router', /^(end$|(\d+ permit|address-family|clear|configure|interface|ip (access-list|prefix-list|tcp)|neighbor|no neighbor|router|show) )/],
];

// rich fills an element with text. It shows `commands` as code, **words** marked, and
// [[till]] and the like as the button that opens it.
function rich(element, text) {
  element.replaceChildren(...text.split('`').flatMap((piece, i) => {
    if (i % 2 === 0) return piece.split(/\[\[(\w+)\]\]/).flatMap((part, n) => (n % 2 ? door(part) : marked(part)));
    const code = document.createElement('code');
    code.textContent = piece;
    mark(code);
    return code;
  }));
  return element;
}
const marked = text => text.split('**').map((part, n) => (n % 2 ? words('mark', part) : part));
// mark labels a command with the place where it is typed, and lets you copy it.
function mark(code) {
  const where = goesIn.find(([, looks]) => looks.test(code.textContent))?.[0];
  if (!where) return;
  code.className = where;
  code.tabIndex = 0;
  code.title = 'Click to copy';
}
// door is the way to one of the tools, right where a text asks for it.
function door(to) {
  if (to === 'terminal') {
    if (!state.opens) return [...make('span', `Open the command line on your own computer, and type \`${enter(state)}\``).childNodes];
    const button = make('button', inTerminal ? 'Open another one' : 'Open the command line', 'open-terminal of-terminal');
    button.type = 'button';
    return inTerminal ? ['Go to your command line. ', button] : button;
  }
  if (to === 'packets' && state.window) {
    const button = make('button', 'Open in Wireshark', 'of-packets');
    button.type = 'button';
    button.dataset.open = '';
    return button;
  }
  if (tabs[to]) {
    const button = make('button', tabs[to][0], 'of-' + to);
    button.type = 'button';
    button.dataset.tab = to;
    return button;
  }
  const link = make('a', 'Download the packets', 'button of-packets');
  link.href = 'packets';
  link.download = '';
  return [link, ...make('span', ' Then, in the project\'s folder on your own computer, type `scripts/wireshark.sh`. It opens your newest download.').childNodes];
}
// tabs are the tools on the page: their door, and the panel they open. The first
// four are pages of the lab's own programs, each in a frame of its own.
const tabs = {
  till: ['Open the card terminal', 'till'],
  shop: ['Open the web shop', 'shop'],
  report: ['Open the sales report', 'report'],
  switch: ['Open the switch report', 'switch'],
  messages: ['Open Messages', 'messages'],
  connections: ['Open Connections', 'calls'],
  logs: ['Open Logs', 'lines'],
  files: ['Open Files', 'copies'],
  codes: ['Open Codes', 'codes'],
  papers: ['Open Papers', 'papers'],
  settings: ['Open Settings', 'rules'],
};
const shows = { messages: showMessages, connections: showConnections, logs: showLogs, files: showFiles, settings: showSettings };
const make = (tag, text = '', look = '') => {
  const element = document.createElement(tag);
  if (look) element.className = look;
  return rich(element, text);
};

const sentence = text => text.charAt(0).toUpperCase() + text.slice(1);

async function send(path, fields = []) {
  byId('problem').textContent = '';
  await looking; // the lab does one thing at a time
  if (path === 'settings' || path === 'files') { // the other pages may come from a program that starts again
    for (const frame of document.querySelectorAll('iframe')) frame.removeAttribute('src');
  }
  const answer = fetch('api/' + path, { method: 'POST', body: new URLSearchParams(fields) });
  setTimeout(refresh, 100);
  try {
    const reply = await answer;
    if (!reply.ok) throw new Error(await reply.text());
    return await reply.json();
  } catch (problem) {
    byId('problem').textContent = sentence(problem.message);
  } finally {
    old = true; // whatever this did, Messages and Logs may have more now
    await refresh();
    showPlain();
  }
}

function showList(state) {
  const list = byId('list');
  const rows = [];
  let track = '';
  for (const d of state.drills) {
    if (d.track !== track) rows.push(make('h2', track = d.track));
    const button = make('button', d.title, d.done ? 'done' : '');
    const hints = d.done && (d.done.hints === 1 ? '1 hint' : `${d.done.hints} hints`);
    button.append(make('small', d.done ? `Solved in ${Math.max(1, d.done.minutes)} min, ${hints}` : d.level));
    button.dataset.id = d.id;
    button.disabled = !!state.busy;
    if (state.now && state.now.id === d.id) button.setAttribute('aria-current', 'true');
    rows.push(button);
  }
  // Redrawing only when something changed keeps the keyboard's place.
  const next = make('nav');
  next.append(...rows);
  if (next.innerHTML !== list.innerHTML) {
    const focused = document.activeElement.dataset.id;
    list.replaceChildren(...rows);
    if (focused) list.querySelector(`[data-id="${focused}"]`).focus();
  }
  const solved = state.drills.filter(d => d.done).length;
  byId('total').textContent = `${solved} of ${state.drills.length} solved`;
  byId('solved').max = state.drills.length;
  byId('solved').value = solved;
}

// showWork says what the lab is doing. The bar is only there for work that has
// steps to count.
function showWork(what, done = 0, steps = 0) {
  if (byId('busy').textContent !== what) byId('busy').textContent = what;
  byId('working').hidden = !what;
  byId('count').hidden = !steps;
  byId('steps').max = steps || 1;
  byId('steps').value = done;
  byId('counted').textContent = `${done} of ${steps}`;
}

// showPlace shows what is true for the place where the lab runs.
function showPlace(state) {
  rich(byId('terminal-is'), terminalIs(state));
  for (const button of document.querySelectorAll('.tool.open-terminal')) button.hidden = !state.opens;
  byId('folder').textContent = 'cd ' + (/^[\w./-]+$/.test(state.folder) ? state.folder : `'${state.folder}'`);
  mark(byId('folder'));
}

// showTools puts on the desk what this lesson or case needs, as far as it works
// in this place.
function showTools(state) {
  const now = state.now;
  const has = tool => now.tools.includes(tool);
  byId('others').hidden = !['terminal', 'packets'].some(has);
  for (const item of byId('tools').querySelectorAll('[data-tool], [data-router], [data-window], [data-open]')) {
    const { tool, router, window: elsewhere, open } = item.dataset;
    item.hidden = !!(tool && !has(tool)) || !!(router && router !== state.router) || !!(elsewhere && state.window) || (open !== undefined && !state.window)
      || (item.classList.contains('open-terminal') && !state.opens);
  }
  const views = has('views') && now.views || [];
  byId('where').hidden = !views.length;
  byId('open-at').hidden ||= !views.length;
  byId('packets').hidden = !has('packets') || (state.window && !views.length && !has('keys'));
  byId('machines').hidden = !state.apart || !has('terminal');
  byId('logs').hidden = !now.parts?.length || has('settings');
  if (byId('at').children.length !== views.length + 1) {
    byId('at').replaceChildren(new Option('every machine, each connection once', ''), ...views.map(name => new Option(name, name)));
    pickView();
  }
}

function showRecord(state) {
  const can = state.drills.filter(d => d.can).map(d => d.can);
  byId('record').hidden = !record;
  byId('none').hidden = can.length > 0;
  byId('some').hidden = !can.length;
  if (byId('skills').children.length !== can.length) byId('skills').replaceChildren(...can.map(c => make('li', 'I can ' + c)));
}

// enter is the command that opens the lab's command line.
const enter = state => state.enter || byId('folder').textContent;

// terminalIs says how to get one, and how to recognise it.
function terminalIs(state) {
  const name = state.terminal === 'here' ? 'lab' : 'desk';
  const looks = `In the lab's command line, every line starts with \`${name}:\``;
  if (state.opens) return looks + '.';
  const how = `For the command line, open a new terminal window on your own computer and type \`${enter(state)}\``;
  return state.terminal === 'here' ? how : `${how} ${looks}.`;
}

// startAgain is what to do when this page gets no answer any more.
const startAgain = {
  here: 'start it again with scripts/drills.sh',
  docker: 'start the lab in Docker again',
  desk: 'stop desk on the map in EVE-NG and start it again',
  away: 'start scripts/eve.sh again',
};

// place makes the place to answer: a box to type in, or tiles to choose from. Either
// way the answer ends up in an input that is called answer.
function place(q, i) {
  const input = make('input');
  input.name = 'answer';
  input.autocomplete = 'off';
  if (!q.choices) {
    const label = make('label', q.ask);
    label.append(input);
    return label;
  }
  input.type = 'hidden';
  const box = make('fieldset');
  box.append(make('legend', q.ask), input, ...q.choices.map(text => {
    const tile = make('label', '', 'tile'), pick = make('input');
    pick.type = 'radio';
    pick.name = 'choice-' + i;
    pick.value = text;
    pick.addEventListener('change', () => { input.value = text; keepPlace(); });
    tile.append(pick, words('span', text));
    return tile;
  }));
  return box;
}

// toDo is a list of actions. Each one can be ticked off, and opening its tool does it too.
function toDo(actions) {
  const list = make('ol', '', 'do');
  list.append(...actions.map((text, i) => {
    const line = make('li'), tick = words('button', i + 1, 'tick-off');
    tick.type = 'button';
    tick.setAttribute('aria-label', `Step ${i + 1} is done`);
    tick.setAttribute('aria-pressed', 'false');
    line.append(tick, make('div', text));
    return line;
  }));
  return list;
}
function tickOff(line, done) {
  line.classList.toggle('did', done);
  line.querySelector('.tick-off').setAttribute('aria-pressed', String(done));
}

// card is one task: what to do, a place for the answer, and why it was right.
function card(title, i, of) {
  const step = make('li', '', 'task');
  const band = make('div', '', 'band');
  band.append(words('p', `Task ${i + 1} of ${of}`), make('h3', title));
  step.append(band);
  return step;
}
function task(q, i, now, of) {
  const step = card(q.title, i, of), form = make('form'), body = make('div', '', 'body'), foot = make('div', '', 'foot');
  if (q.read) body.append(make('p', q.read));
  if (q.do) body.append(toDo(q.do));
  if (q.more) {
    const more = make('details');
    more.append(make('summary', 'Good to know'), make('p', q.more));
    body.append(more);
  }
  foot.append(place(q, i), make('button', now.counted ? 'Next' : 'Check', 'go'), make('p', '', 'reply'));
  foot.lastChild.setAttribute('role', 'status');
  if (body.children.length) form.append(body);
  form.append(foot);
  step.append(form);
  return step;
}

const path = () => [...byId('path').children];
const inputs = () => [...document.querySelectorAll('[name=answer]')];

// goTo shows one task. -1 is for a lesson or case that is finished.
function goTo(step) {
  const moved = step !== at;
  at = step;
  path().forEach((row, i) => { row.hidden = i !== at; });
  byId('stepper').replaceChildren(...path().map((row, i) => {
    const line = make('li'), done = row.classList.contains('done');
    const button = words('button', done ? '\u2713' : i + 1, done ? 'done' : '');
    button.type = 'button';
    button.dataset.step = i;
    button.setAttribute('aria-label', `Task ${i + 1}: ${row.querySelector('h3').textContent}${done ? ', done' : ''}`);
    if (i === at) button.setAttribute('aria-current', 'step');
    line.append(button);
    return line;
  }));
  byId('findings').hidden = !path()[at]?.querySelector('#check');
  byId('stepper').hidden = at === -1 || !working();
  // The first tool that the task asks for comes to the front.
  if (moved) {
    everything = false;
    openTab(opensIn(path()[at])[0] ?? tab);
  }
  keepPlace();
}

// praise shows that an answer was right, and why. After that, the answer stays as it is.
function praise(step, why) {
  const row = path()[step], reply = row.querySelector('.reply');
  row.classList.add('done');
  row.dataset.why = why;
  for (const input of row.querySelectorAll('.foot input')) {
    if (input.type === 'radio') input.disabled = true;
    else input.readOnly = true;
  }
  reply.className = 'reply right';
  reply.replaceChildren(words('b', 'Right. '), ...make('span', why).childNodes);
  const button = row.querySelector('.foot .go');
  button.textContent = step + 1 < path().length ? 'Next task' : 'Finish';
}

// keepPlace remembers where the learner is, for when the page is loaded again.
function keepPlace() {
  if (!state?.now || laying) return;
  sessionStorage.setItem('place', JSON.stringify({ shown, at, taken, why: path().map(row => (row.classList.contains('done') ? row.dataset.why ?? '' : null)), answers: inputs().map(input => input.value) }));
}

// road draws the way that a sale takes, with a sign for each company.
const stations = {
  checkout: ['till', 'Merchant'], 'payment-processor': ['company', 'Payment processor'], 'settings-server': ['settings', 'Settings server'], switch: ['switch', 'Switch'],
  bank: ['bank', 'Issuing bank'],
};
function road(parts) {
  return parts.map(part => {
    const [sign, name] = stations[part];
    return words('li', name, 'of-' + sign);
  });
}

// lay puts a new lesson or case on the page.
let laying = false;
function lay(now) {
  const kept = JSON.parse(sessionStorage.getItem('place') || '{}');
  const same = kept.shown === now.began;
  laying = true;
  shown = now.began;
  taken = now.lesson || now.solved || (same ? kept.taken : false);
  for (const id of ['findings', 'forms', 'talks', 'wrote', 'dialled', 'compared']) byId(id).replaceChildren();
  for (const id of ['saved', 'kept', 'score', 'still']) byId(id).textContent = '';
  for (const id of ['find-it', 'update', 'filter']) byId(id).value = '';
  byId('checks').checked = false;
  openLines.clear();
  tab = '';
  old = true;
  for (const frame of document.querySelectorAll('iframe')) frame.removeAttribute('src');
  byId('tell').hidden = true;
  byId('change').value = changeRecord;
  for (const details of byId('drill').querySelectorAll('details')) details.open = false;
  byId('logs').open = byId('packets').open = !now.lesson;
  byId('here').replaceChildren(...road(now.road));

  // The last task of a case is the repair, or handing in the answers.
  const last = !now.lesson && (now.repair || now.counted), of = now.questions.length + last;
  byId('path').replaceChildren(...now.questions.map((q, i) => task(q, i, now, of)));
  if (last) {
    const step = card(now.repair ? 'Repair it' : 'Hand in your answers', of - 1, of), body = byId('end').content.cloneNode(true);
    rich(body.querySelector('p'), now.fix || 'The lab compares your answers with what really happened.');
    rich(body.querySelector('small'), !now.repair ? '' : now.tools.includes('settings') ? 'Change one thing at a time. When you check, the lab makes its own sales to see if everything works.'
      : 'Change one thing at a time, and restart that part. When you check, the lab makes its own sales to see if everything works.');
    step.append(body);
    byId('path').append(step);
  }
  byId('ended').textContent = now.lesson ? 'Lesson done' : 'Case solved';
  byId('writing').textContent = now.lesson ? 'Put it in your own words' : 'Write the update';
  byId('write').textContent = now.lesson
    ? 'Explain it to a friend who knows nothing about payments, in two or three sentences.'
    : 'Write two or three sentences to the person who complained. Say what happened, what it means for them, and what comes next.';
  if (same) {
    inputs().forEach((input, i) => {
      input.value = kept.answers[i] ?? '';
      for (const pick of input.parentElement.querySelectorAll('[type=radio]')) pick.checked = pick.value === input.value;
    });
    kept.why.forEach((why, i) => {
      if (why === null || !path()[i]) return;
      if (now.counted) path()[i].classList.add('done');
      else if (i < now.questions.length) praise(i, why);
    });
  }
  at = NaN;
  laying = false;
  goTo(now.solved ? -1 : same ? kept.at : 0);
  scrollTo(0, 0);
}

// The tools of the page. They are read again when the learner comes back to them, but
// not all the time: an open page must not keep the lab awake.
let tab = '';
let old = true; // what they show may have changed
let looking = Promise.resolve();
let seen = {}; // what the lab gave to each
const openLines = new Set(); // which ones the learner has opened

// working is whether the tools are on the desk: not before the phone was answered.
const working = () => !!state?.now && (state.now.lesson || state.now.solved || taken && !!state.now.urgency);

// opensIn lists the tools that the text of a task opens.
const opensIn = row => [...row?.querySelectorAll('[data-tab]') ?? []].map(button => button.dataset.tab).filter(name => state.now.tools.includes(name));

// needed is what the open task asks for. A task that goes on with the same evidence
// keeps the tools of the one before it. One that is only there to think needs none.
function needed(all) {
  const now = state.now, row = path()[at];
  // At a network, and in a pile of alerts, choosing the tool is part of the work.
  if (everything || now.counted || now.tools.includes('terminal')) return all;
  if (!row || row.querySelector('.tile') && !row.querySelector('.do')) return [];
  for (let i = at; i >= 0; i--) {
    const opens = opensIn(path()[i]);
    if (opens.length) return all.filter(name => opens.includes(name));
  }
  return [];
}

function showPlain() {
  const now = state?.now;
  const all = now ? Object.keys(tabs).filter(name => now.tools.includes(name)) : [];
  const mine = now ? needed(all) : [];
  const more = all.length - mine.length;
  byId('plain').hidden = !mine.length;
  byId('your-tools').hidden = !!mine.length;
  byId('tools').hidden = !now || !working() || !mine.length && !now.tools.includes('terminal');
  byId('drill').classList.toggle('only-text', byId('tools').hidden);
  // In a case, the other tools are one click away. A lesson has no use for them.
  byId('look-around').hidden = everything || !more;
  byId('more-tools').hidden = !everything && (!more || !!now?.lesson);
  byId('more-tools').textContent = everything ? 'Fewer tools' : `${more} more ${more === 1 ? 'tool' : 'tools'}`;
  byId('more-tools').setAttribute('aria-pressed', String(everything));
  if (!mine.length) return;
  if (!mine.includes(tab)) tab = mine[0];
  for (const name of Object.keys(tabs)) {
    byId('tab-' + name).hidden = !mine.includes(name);
    byId('tab-' + name).setAttribute('aria-selected', String(name === tab));
    byId('tab-' + name).tabIndex = name === tab ? 0 : -1;
    byId(tabs[name][1]).hidden = name !== tab;
  }
  byId('plain').className = 'of-' + tab;
  byId('find-it').placeholder = tab === 'connections' ? 'A port or a result' : 'An amount, a sale ID or a code';
  byId('search').hidden = !['messages', 'logs', 'connections'].includes(tab);
  if (!old || state.busy || now.resting || byId('drill').hidden || !working()) return;
  if (shows[tab]) return look();
  old = false;
  byId('trouble').textContent = '';
  const frame = byId(tabs[tab][1]).querySelector('iframe');
  if (!frame) return;
  const page = { till: state.till, shop: state.till + 'shop/', report: state.till + 'report.html', switch: now.report }[tab];
  // A half finished sale stays where it is. The reports are read again.
  if (!['till', 'shop'].includes(tab) || frame.getAttribute('src') !== page) frame.src = page;
}

function look() {
  old = false;
  const from = shown, what = tab;
  looking = (async () => {
    byId('trouble').textContent = '';
    try {
      const reply = await fetch('api/' + what);
      if (!reply.ok) throw new Error(await reply.text());
      const list = await reply.json();
      if (from !== shown) return; // another one has started
      seen[what] = list;
      shows[what]();
    } catch (problem) {
      byId('trouble').textContent = sentence(problem.message);
    }
  })();
}

const dollars = cents => '$' + (cents / 100).toFixed(2);
const clock = at => new Date(at).toLocaleTimeString([], { hour12: false });
const field = (message, number) => message?.fields.find(f => f.number === number)?.value ?? '';
const wanted = text => text.toLowerCase().includes(byId('find-it').value.trim().toLowerCase());

// An echo test can also be the payment processor's first words on a new line.
const signsOn = message => field(message, 70) === '001';

// theQuestion and theAnswer say in words what the two companies said.
function theQuestion(message) {
  const cents = dollars(field(message, 4)), card = 'the card that ends in ' + field(message, 2).slice(-4);
  return {
    '0100': `The question: can ${card} pay ${cents}? Please hold the money.`,
    '0200': `The question: can ${card} pay ${cents}?`,
    '0220': field(message, 38) ? `The news: the capture: please pay out the ${cents} that you hold.` : `The news: ${card} has already paid ${cents}, while the line was down.`,
    '0420': `The reversal: please take back the sale of ${cents}, because no answer ever came.`,
    '0800': signsOn(message) ? `The question: may I sign on? I am number ${field(message, 32)}.` : 'The echo test: are you there?',
  }[message.type] ?? '';
}
function theAnswer(question, answer) {
  if (!answer) return 'There was no answer.';
  const seconds = (new Date(answer.at) - new Date(question.at)) / 1000;
  const when = seconds < 0.1 ? 'at once' : `after ${seconds.toFixed(1)} seconds`;
  if (question.type === '0800' && !signsOn(question)) return `The answer came ${when}: yes, I am here.`;
  return `The answer came ${when}: ${field(answer, 39) === '00' ? 'yes' : 'no'}.`;
}
// official is what the card industry calls a field, if the lab's name is simpler.
const official = {
  2: 'PAN', 7: 'transmission date and time', 11: 'system trace audit number', 18: 'MCC', 22: 'POS entry mode', 32: 'acquiring institution ID', 37: 'retrieval reference number, RRN',
  38: 'authorization ID response', 42: 'MID', 43: 'card acceptor name and location', 48: 'additional data: ECI and CAVV', 52: 'PIN block', 55: 'EMV data', 70: 'network management code',
  90: 'original data elements',
};
const entries = { '01': 'the number was typed in', '05': 'chip', '07': 'contactless, a tap', '81': 'an order in a web shop', '90': 'stripe' };
const pinChecks = { '010002': 'the chip checked the PIN', '020000': 'the bank checks the PIN', '1F0302': 'nobody asked for a PIN' };
// explain says what the value of a field stands for, if it isn't clear by itself.
function explain(f) {
  switch (f.number) {
    case 1: return 'which fields follow';
    case 2: return 'the middle is hidden, as the card rules ask';
    case 3: return f.value === '000000' ? 'a purchase' : '';
    case 4: return dollars(f.value);
    case 7: return f.value.replace(/(..)(..)(..)(..)(..)/, 'month $1, day $2, $3:$4:$5 UTC');
    case 22: return entries[f.value.slice(0, 2)] ?? '';
    case 39: return [...byId('codes').querySelectorAll('tr')].find(row => row.cells[0].textContent === f.value)?.cells[1].textContent ?? '';
    case 48: return { '05': 'the customer said yes, and here is the proof', '07': 'no proof that the customer said yes' }[f.value.slice(0, 2)] ?? '';
    case 49: return f.value === '840' ? 'US dollars' : '';
    case 52: return 'encrypted, so that only the bank can read it';
    case 70: return { '001': 'sign on', '301': 'echo test: are you there?' }[f.value] ?? '';
    case 55: return f.name.endsWith(': Amount') ? dollars(f.value) + ', signed by the card' : f.name.endsWith(': PIN check') ? pinChecks[f.value] ?? '' : '';
  }
  return '';
}

// folded is a line that opens, and stays open when the list is read again.
function folded(key, summary, inside) {
  const box = make('details');
  box.open = openLines.has(key);
  const line = make('summary');
  line.append(...summary);
  box.append(line);
  const fill = () => { if (box.open && box.children.length === 1) box.append(...inside()); };
  fill();
  box.addEventListener('toggle', () => {
    fill();
    openLines[box.open ? 'add' : 'delete'](key);
  });
  return box;
}
// words is text that has to be shown as it is, whatever is in it.
function words(tag, text, look = '') {
  const element = document.createElement(tag);
  element.textContent = text;
  if (look) element.className = look;
  return element;
}

// asWritten is a value the way that a screen may show it.
const asWritten = f => (f.number === 2 ? f.value.slice(0, 6) + '*'.repeat(f.value.length - 10) + f.value.slice(-4) : f.value);

function showMessages() {
  const { exchanges, locked } = seen.messages;
  // Only say where a message went if there is more than one place.
  const places = new Set(exchanges.map(e => e.to)).size > 1;
  byId('messages').classList.toggle('places', places);
  byId('unread').textContent = locked ? `${locked} encrypted ${locked === 1 ? 'connection is' : 'connections are'} not in this list, because nobody on the network can read what is said there. Not even this page.` : '';
  const talks = exchanges.filter(({ question, answer }) => (byId('checks').checked || question.type !== '0800')
    && wanted([question, answer].filter(Boolean).flatMap(m => [m.type, signsOn(m) ? 'Sign-on' : '', dollars(field(m, 4)), ...m.fields.map(f => f.value)]).join('\n')));
  byId('talks').replaceChildren(...talks.map(({ to, question, answer }) => {
    const code = answer && field(answer, 39);
    const check = question.type === '0800';
    const row = folded(to + question.at + question.type + field(question, 11), [
      words('span', clock(question.at)), words('span', field(question, 2) && '\u2022\u2022' + field(question, 2).slice(-4)),
      words('span', signsOn(question) ? 'Sign-on' : check ? 'Echo test' : dollars(field(question, 4))), ...(places ? [words('span', to.split(':').pop())] : []), words('span', `${question.type} \u2192 ${answer?.type ?? '?'}`),
      words('b', !answer ? 'No answer' : code !== '00' ? code + (check ? ' Refused' : ' Declined') : check ? 'OK' : '00 Approved', !answer || code && code !== '00' ? 'no' : 'yes'),
    ], () => [words('p', `Sent to ${to}. ${theQuestion(question)} ${theAnswer(question, answer)}`), ...inside(question, answer)]);
    row.firstChild.className = 'talk-row';
    return row;
  }));
  if (!talks.length) byId('talks').append(nothing());
}

// inside puts the fields of a question and its answer next to each other. Most
// come back unchanged, so what the bank added stands out.
function inside(question, answer) {
  const table = make('table', '', 'fields');
  const heads = make('tr');
  heads.append(...['Field', 'Name', 'Request', 'Response'].map(text => words('th', text)));
  const first = make('tr');
  first.append(words('th', '0'), words('td', 'Message type'), words('td', question.type, 'value'), words('td', answer?.type ?? '', 'value'));
  table.append(heads, first);
  // The chip has several values in one field, so the name is part of the key.
  const key = f => f.number + f.name;
  const all = new Map([question, answer].filter(Boolean).flatMap(m => m.fields).map(f => [key(f), f]));
  for (const [id, { number, name }] of [...all].sort(([, a], [, b]) => a.number - b.number)) {
    const row = make('tr'), called = words('td', name);
    if (official[number]) called.append(words('small', official[number]));
    row.append(words('th', number), called, ...[question, answer].map(m => {
      const cell = make('td'), f = m?.fields.find(other => key(other) === id);
      if (!f) return cell;
      cell.append(words('span', asWritten(f), 'value'));
      if (explain(f)) cell.append(words('small', explain(f)));
      return cell;
    }));
    table.append(row);
  }
  const raw = make('details');
  raw.append(words('summary', 'As it really travels'), ...[question, answer].filter(Boolean).map(m => {
    // Nobody hides anything on the line itself.
    const [before, ...after] = field(m, 2) ? m.raw.split(field(m, 2)) : [m.raw], code = words('code', before);
    if (after.length) code.append(words('mark', field(m, 2)), after.join(field(m, 2)));
    return code;
  }), words('p', 'This is what a stranger on the network sees. The type comes first, then the list of the fields that follow, and then their values, one after another. Their names never travel: both sides know them by heart. A dot stands for something that isn\'t text.'));
  return [table, raw];
}

// How a try to reach another program ended.
const ends = {
  Connected: 'Somebody picked up, and both sides talk.',
  Refused: 'The computer was reached, but nobody listens on that port. The no came at once.',
  'No reply': 'The call got lost on the way. Nobody said yes or no.',
  Silent: 'Somebody picked up, heard the question, and never said a word.',
  'Went quiet': 'They talked before. Then the caller asked something, and no answer came any more.',
  'Hung up': 'Somebody picked up, heard the first words, and closed the line without an answer.',
  'Broken off': 'Somebody picked up, but the caller broke it off during the greeting, before it sent anything. It did not trust what it saw.',
};
function showConnections() {
  const calls = seen.connections.filter(c => wanted([c.to, c.result].join('\n')));
  byId('dialled').replaceChildren(...calls.map(c => folded(c.to + c.result + c.first, [
    words('span', clock(c.last)), words('span', c.to), words('b', c.result, c.result === 'Connected' ? 'yes' : 'no'), words('span', c.times > 1 ? `${c.times} times` : 'Once'),
  ], () => {
    const heard = [['The caller', c.asked], ['The other side', c.answered]].filter(([, text]) => text);
    return [words('p', ends[c.result] + (c.times > 1 ? ` The first time was at ${clock(c.first)}.` : '')),
      ...(heard.length ? [words('h5', 'What a stranger on the network sees')] : []), ...heard.flatMap(([who, text]) => [words('small', who), words('code', text.slice(0, 200))])];
  })));
  if (!calls.length) byId('dialled').append(nothing());
}

function showFiles() {
  byId('compared').replaceChildren(...seen.files.map(f => {
    const changed = f.lines.some(l => l.added || l.gone);
    const row = folded(f.name, [words('b', f.name), words('code', f.used), words('code', f.approved), words('small', f.why ?? '')], () => {
      // Around a change, a few lines are enough to see where it is.
      const near = i => !changed || f.lines.slice(Math.max(0, i - 3), i + 4).some(l => l.added || l.gone);
      const text = make('div', '', 'lines');
      text.append(...f.lines.map((l, i) => near(i) && words('code', l.text || ' ', l.added ? 'added' : l.gone ? 'gone' : '')).filter(Boolean));
      const back = make('button', 'Put the approved copy back', 'go');
      back.type = 'button';
      back.dataset.file = f.name;
      return [words('p', changed ? 'Green lines are only in the file that is in use. Crossed out lines are only in the approved copy.' : 'It is the same as the approved copy.'), text, ...(changed ? [back] : [])];
    });
    return row;
  }));
}

const labels = { cents: 'amount', approval: 'auth ID', pin_key_check: 'PIN key fingerprint' };
function showLogs() {
  const lines = seen.logs.map(({ part, line }) => {
    let said;
    try {
      said = JSON.parse(line);
    } catch {
      said = { msg: line };
    }
    const { time, level, msg, part: _, ...rest } = said;
    // The whole line is one click away.
    const details = Object.entries(rest).filter(([name, value]) => value !== false && !['terminal', 'trace'].includes(name)).map(([name, value]) => {
      const money = name === 'cents' || name === 'balance' || name === 'refunded' || name.endsWith('_cents');
      return `${labels[name] ?? name.replace(/_cents$/, '').replaceAll('_', ' ').replace('pin', 'PIN')}: ${money ? dollars(value) : value === '' ? 'none' : typeof value === 'object' ? JSON.stringify(value) : value}`;
    });
    return { part, line, time, warning: level && level !== 'INFO', msg: String(msg ?? ''), details };
  }).filter(l => wanted([l.part, l.msg, ...l.details, l.line].join('\n')));
  const most = 200;
  byId('wrote').replaceChildren(...lines.slice(0, most).map(l => {
    const box = folded(l.part + l.line, [words('span', l.time ? clock(l.time) : ''), words('span', l.part), words('b', l.msg), words('small', l.details.join(', '))],
      () => [words('code', l.line)]);
    box.classList.toggle('warning', !!l.warning);
    return box;
  }));
  if (!lines.length) byId('wrote').append(nothing());
  if (lines.length > most) byId('wrote').append(words('p', `These are the newest ${most} of ${lines.length} lines. Type something in Find to see others.`));
}
const nothing = () => words('p', byId('find-it').value.trim() ? 'Nothing here has that in it.' : 'Nothing yet.');

function showSettings() {
  const typed = new Map([...byId('forms').querySelectorAll('[data-was]')].filter(isNew).map(input => [input.id, [input.value, input.disabled]]));
  byId('forms').replaceChildren(...seen.settings.map(part => {
    const form = make('form');
    form.dataset.part = part.id;
    form.append(words('h4', part.title));
    // The rules come first. Where a program finds its files and the other companies is
    // for the few cases that are about that.
    const rest = make('details'), off = make('details');
    rest.append(words('summary', 'Addresses and files'));
    off.append(words('summary', 'Rules that are switched off'));
    let group; // settings that are switched on together stand under one note
    for (const s of part.settings) {
      const options = oneOf[s.name] ?? (s.choices?.length > 1 ? s.choices.map(c => [c.file.replace('certs/', ''), c.file]) : null);
      const input = make(s.list ? 'textarea' : options ? 'select' : 'input');
      if (options) input.append(...options.map(([text, value]) => new Option(text, value)));
      if (s.list) input.rows = s.value.trim().split('\n').length + 1;
      input.id = `set-${part.id}-${s.name}`;
      input.name = s.name;
      input.value = s.value;
      input.dataset.was = s.off ? '' : input.value;
      input.disabled = !!s.off;
      input.autocomplete = 'off';
      input.spellcheck = false;
      if (typed.has(input.id)) [input.value, input.disabled] = typed.get(input.id);
      const label = make('label');
      label.append(words('span', called[s.name] ?? sentence(s.name.replaceAll('-', ' '))), input);
      if (!s.optional || s.note) {
        group = make('div', '', 'setting');
        if (s.note) group.append(words('small', s.note));
        if (s.optional) {
          const on = make('label', '', 'on-off'), box = make('input');
          box.type = 'checkbox';
          box.checked = !input.disabled;
          box.addEventListener('change', () => { for (const one of box.closest('.setting').querySelectorAll('[data-was]')) one.disabled = !box.checked; });
          on.append(box, words('span', 'Switched on'));
          group.append(on);
        }
        const rule = s.optional || s.list || s.name in oneOf || /^\d+(\.\d+)?[a-z]?$/.test(s.value);
        (s.optional && s.off ? off : rule ? form : rest).append(group);
      }
      group.append(label, ...(s.optional ? [] : s.choices ?? []).map(c => {
        const about = make('p', '', 'about');
        about.append(words('b', c.file.replace('certs/', '')), ' ' + c.about);
        return about;
      }));
    }
    if (form.children.length + off.children.length === 2) form.append(words('p', 'It has no rules of its own for a sale.'));
    if (off.children.length > 1) form.append(off);
    form.append(rest);
    form.append(make('button', 'Save and restart', 'go'), words('p', '', 'reply'));
    form.lastChild.setAttribute('role', 'status');
    return form;
  }));
}
// A setting that is switched off has no value.
const now = input => (input.disabled ? '' : input.value);
const isNew = input => now(input) !== input.dataset.was;
const oneOf = {
  'credit-cards': [['One message', 'one-message'], ['Two messages', 'two-messages']],
  'customer-proof': [['Pass it on to the bank', 'pass-on'], ['Keep it in our books', 'keep']],
  'web-shop-confirm': [['Yes', 'true'], ['No', 'false']],
};
const called = {
  'credit-cards': 'A credit card pays with', 'sign-on': 'Institution ID', 'merchant-category': 'Merchant category code (MCC)', 'customer-proof': 'The proof', 'web-shop-confirm': 'Ask the customer', 'tap-limit': 'Largest tap', 'online-limit': 'Largest order without a yes',
  'bank-ca': 'Signer that it trusts', 'store-ca': 'Signer that it trusts', 'harbour-ca': 'Signer that it trusts', 'settings-key': 'Key that it checks with', 'web-shop-policy': 'The rule', cert: 'Certificate', key: 'Its key',
  bank: 'Calls the bank at', 'our-bank': 'Calls our bank at', 'harbour-bank': 'Calls Harbour at', addr: 'Listens on', listen: 'Listens on', gateway: 'Calls the payment processor at', keys: 'Keys', settings: 'Accounts and keys', routes: 'First digits, bank',
};

function openTab(name) {
  tab = name;
  old = true;
  showPlain();
}
byId('forms').addEventListener('submit', async e => {
  e.preventDefault();
  const form = e.target, changed = [...form.querySelectorAll('[data-was]')].filter(isNew);
  const done = await send('settings', [['part', form.dataset.part], ...changed.flatMap(input => [['name', input.name], ['value', now(input)]])]);
  if (done === undefined) return; // the page says why, and what was typed stays
  for (const input of changed) input.dataset.was = now(input);
  await looking;
  const again = byId('forms').querySelector(`[data-part="${form.dataset.part}"] .reply`);
  if (again) again.textContent = changed.length ? 'Saved, and running with the new setting.' : 'Restarted. Nothing was changed.';
});
byId('compared').addEventListener('click', async e => {
  if (e.target.dataset.file) await send('files', [['name', e.target.dataset.file]]);
});
byId('search').addEventListener('submit', e => e.preventDefault());
for (const [id, event] of [['find-it', 'input'], ['checks', 'change']]) {
  byId(id).addEventListener(event, () => { if (seen[tab]) shows[tab]?.(); });
}
byId('look-again').addEventListener('click', () => openTab(tab));
byId('tabs').addEventListener('keydown', e => {
  const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
  if (!step) return;
  e.preventDefault();
  const mine = [...byId('tabs').querySelectorAll('[data-tab]')].filter(button => !button.hidden);
  const next = mine[(mine.findIndex(button => button.dataset.tab === tab) + step + mine.length) % mine.length];
  openTab(next.dataset.tab);
  next.focus();
});
for (const id of ['more-tools', 'look-around']) {
  byId(id).addEventListener('click', () => {
    everything = !everything;
    showPlain();
    if (everything) byId('plain').scrollIntoView({ block: 'nearest' });
  });
}
// The pages in the frames say how tall they are, so that only this page scrolls.
window.addEventListener('message', e => {
  const frame = [...document.querySelectorAll('#plain iframe')].find(one => one.contentWindow === e.source);
  const height = Number(e.data?.height);
  if (frame && height > 0) frame.style.height = Math.min(Math.ceil(height), 20000) + 'px';
});
window.addEventListener('focus', () => {
  old = true;
  if (state) showPlain();
});

// upNext is the first lesson or case after this one that isn't solved yet.
function upNext(state) {
  const here = state.drills.findIndex(d => d.id === state.now?.id);
  return [...state.drills.slice(here + 1), ...state.drills.slice(0, here + 1)].find(d => !d.done);
}

function showStart(state) {
  const inside = state.now && !home && !record;
  byId('start').hidden = !!inside;
  byId('drill').hidden = byId('home').hidden = !inside;
  byId('welcome').hidden = record || !!state.busy;
  const back = state.now && !state.now.solved;
  const next = back ? state.drills.find(d => d.id === state.now.id) : upNext(state);
  byId('next').hidden = !next && !back;
  byId('next').disabled = !!state.busy;
  byId('next').textContent = back ? 'Go on with this one' : next ? (state.drills.some(d => d.done) ? 'Start the next one' : 'Start here') : '';
  rich(byId('next-is'), back ? `You are in the middle of **${next?.title ?? 'a surprise'}**`
    : next ? `${next.level} **${next.title}**` : 'You have solved everything. Pick any one to do it again, or let us surprise you.');
}

function showDrill(state) {
  const now = state.now;
  if (!now) {
    shown = 0;
    return;
  }
  const row = state.drills.find(d => d.id === now.id) || { track: 'Surprise', level: 'Find out', title: 'Mystery case' };
  if (shown !== now.began) lay(now);
  byId('kind').textContent = `${row.track}. ${row.level}`;
  byId('title').textContent = row.title;
  rich(byId('complaint'), now.complaint);
  rich(byId('intro'), now.lesson && !(at > 0) ? now.complaint : '');
  byId('you').textContent = now.you ?? '';
  const [name, ...when] = (now.from ?? '').split('. ');
  byId('from').textContent = name;
  byId('when').textContent = when.join('. ');
  byId('face').textContent = name.replace(/^The /, '').charAt(0).toUpperCase();
  byId('call').hidden = now.lesson;
  byId('call').className = working() ? 'taken' : 'ringing';
  byId('path').hidden = !working();
  byId('papers').querySelector('div').replaceChildren(...(now.papers ?? []).flatMap(paper => [words('h5', paper.title), words('pre', paper.text)]));
  for (const button of byId('urgent').querySelectorAll('[data-level]')) {
    button.setAttribute('aria-pressed', String(!!now.urgency && now.urgency.given === button.dataset.level));
  }
  byId('dig').hidden = !now.urgency || taken;
  byId('verdict').textContent = !now.urgency || taken ? '' : `${now.urgency.given === now.urgency.ours ? 'We agree' : `We would say: ${now.urgency.ours}`}. ${now.urgency.why}`;
  byId('resting').hidden = !now.resting;
  if (!state.busy) {
    const rows = now.parts.map(part => {
      const line = make('tr');
      const button = make('button', 'Restart');
      button.type = 'button';
      button.dataset.part = part.id;
      button.setAttribute('aria-label', 'Restart: ' + part.title);
      const name = make('td', part.title);
      name.append(make('small', part.running ? 'Running' : 'Stopped', part.running ? '' : 'stopped'));
      const last = make('td');
      last.append(button);
      line.append(name, make('td', now.tools.includes('terminal') ? `\`tail logs/${part.id}.log\` \`nano settings/${part.id}.conf\`` : ''), last);
      return line;
    });
    const table = make('table');
    table.append(...rows);
    if (table.innerHTML !== byId('parts').innerHTML) byId('parts').replaceChildren(...rows);
    showTools(state);
  }
  byId('nopackets').textContent = now.no_packets ? `Packets aren't being recorded: ${now.no_packets}` : '';
  if (byId('hints').children.length !== now.hints.length) {
    byId('hints').replaceChildren(...now.hints.map(h => make('li', h)));
  }
  byId('hint').textContent = now.hints_left ? `Show a hint (${now.hints_left} left)` : 'No more hints';
  byId('help').hidden = now.solved || !working();
  if (now.solved && byId('learned').hidden) {
    goTo(-1);
  }
  byId('learned').hidden = byId('leave').hidden = !now.solved;
  if (now.solved) {
    for (const id of ['cause', 'work', 'study', 'explain', 'tell']) rich(byId(id), now.learned[id]);
    byId('references').replaceChildren(...(now.references || []).map(ref => {
      const line = make('li');
      if (!ref.link) return rich(line, ref.name);
      const link = make('a', ref.name);
      link.href = ref.link;
      link.target = '_blank';
      link.rel = 'noopener';
      line.append(link);
      return line;
    }));
    byId('pros').hidden = !now.learned.pro;
    rich(byId('pro'), now.learned.pro ?? '');
    byId('changed').hidden = !now.changes;
    byId('alarm').hidden = !now.alarm;
    if (now.alarm) {
      byId('wanted').textContent = now.alarm.ask + ' Type a filter that would have raised the alarm.';
      byId('example').textContent = now.alarm.example;
      byId('because').textContent = now.alarm.why;
    }
    const next = upNext(state);
    byId('next-one').hidden = !next;
    byId('next-one').textContent = next ? `Next: ${next.title}` : '';
  }
  for (const button of byId('drill').querySelectorAll('button')) button.disabled = !!state.busy;
  byId('hint').disabled = !!state.busy || !now.hints_left;
  for (const button of byId('urgent').querySelectorAll('[data-level]')) button.disabled = !!state.busy || !!now.urgency;
}

async function refresh() {
  const mine = ++asked;
  let now;
  try {
    now = await (await fetch('api/state', { signal: AbortSignal.timeout(10000) })).text();
    if (mine !== asked || now === said) return; // an old answer, or nothing new
    state = JSON.parse(now);
    said = now;
  } catch {
    if (mine !== asked) return;
    said = '';
    showWork(`The drills program has stopped. If it does not come back in a few seconds, ${startAgain[state?.terminal] ?? 'start the lab again'}.`);
    return;
  }
  show();
}

function show() {
  if (!state) return;
  showWork(state.busy, state.done, state.steps);
  byId('surprise').disabled = !!state.busy;
  showPlace(state);
  showList(state);
  showRecord(state);
  showStart(state);
  showDrill(state);
  showPlain();
}

// begin starts a lesson or case, or goes back to the one that is open.
function begin(id) {
  record = home = false;
  if (id !== undefined && id === state.now?.id) show();
  else send('start', id === undefined ? [] : [['id', id]]);
  scrollTo(0, 0);
}

byId('list').addEventListener('click', e => {
  const button = e.target.closest('button');
  if (button) begin(button.dataset.id);
});
byId('surprise').addEventListener('click', () => begin());
byId('next').addEventListener('click', () => begin(state.now && !state.now.solved ? state.now.id : upNext(state).id));
byId('next-one').addEventListener('click', () => begin(upNext(state).id));
for (const button of document.querySelectorAll('.again')) button.addEventListener('click', () => begin('again'));
byId('home').addEventListener('click', () => {
  home = true;
  show();
  scrollTo(0, 0);
});
for (const [id, open] of [['mine', true], ['back', false]]) {
  byId(id).addEventListener('click', () => {
    record = open;
    show();
    scrollTo(0, 0);
  });
}
byId('urgent').addEventListener('click', e => {
  if (e.target.dataset.level) send('urgent', [['level', e.target.dataset.level]]);
});
byId('compare').addEventListener('click', async () => {
  await send('update', [['text', byId('update').value]]);
  byId('tell').hidden = false;
});
byId('keep').addEventListener('click', async () => {
  byId('kept').textContent = '';
  if (await send('change', [['text', byId('change').value]]) !== undefined) byId('kept').textContent = 'Saved. Your record has a button to download the case file.';
});
byId('alarm').querySelector('form').addEventListener('submit', async e => {
  e.preventDefault();
  byId('score').textContent = '';
  const s = await send('alarm', [['filter', byId('filter').value]]);
  if (!s) return;
  const wrong = s.false_alarms ? `${s.false_alarms} ${s.false_alarms === 1 ? 'packet' : 'packets'} (look at number ${s.first_false})` : 'none';
  const end = s.caught === s.events && !s.false_alarms ? ' Saved in your record.'
    : s.caught < s.events ? ' Something slipped through.' : ' It cried wolf.';
  byId('score').textContent = `Caught ${s.caught} of ${s.events}. False alarms: ${wrong}.${end}`;
});
byId('hint').addEventListener('click', () => send('hint'));
byId('parts').addEventListener('click', e => {
  if (e.target.dataset.part) send('restart', [['part', e.target.dataset.part]]);
});
function pickView() {
  const at = byId('at').value;
  byId('twice').hidden = !at.startsWith('provider-');
  for (const link of byId('tools').querySelectorAll('a[download][href^=packets]')) {
    link.href = 'packets?at=' + at + (link.dataset.keys ? '&keys=yes' : '');
  }
}
byId('at').addEventListener('change', pickView);
// The doors to the terminal and to Wireshark, and the commands, can be anywhere.
document.addEventListener('click', async e => {
  const button = e.target.closest('button');
  if (button?.dataset.tab) {
    openTab(button.dataset.tab);
    if (!byId('tabs').contains(button)) {
      byId('plain').scrollIntoView({ block: 'nearest' });
      byId('plain').animate?.([{ outline: '4px solid var(--sage)', outlineOffset: '6px' }, { outline: '4px solid transparent', outlineOffset: '6px' }], 900);
    }
  } else if (button?.classList.contains('open-terminal')) {
    if (await send('terminal') !== undefined) inTerminal = true;
  } else if (button?.dataset.open !== undefined) {
    const saved = await send('wireshark', [['keys', button.dataset.open], ['at', byId('at').value]]);
    if (saved) rich(byId('saved'), 'Saved as `' + saved + '`');
  } else if (e.target.matches('code[tabindex]')) {
    copy(e.target);
  }
});
document.addEventListener('keydown', e => {
  if (e.key === 'Enter' && e.target.matches('code[tabindex]')) copy(e.target);
});
let quiet;
async function copy(code) {
  await navigator.clipboard.writeText(code.textContent);
  const mac = navigator.platform.startsWith('Mac');
  const keys = mac ? 'Cmd-V' : code.className === 'wireshark' ? 'Ctrl-V' : 'Ctrl-Shift-V';
  const inWireshark = code.className === 'wireshark';
  byId('copied').textContent = `Copied. Paste it ${inWireshark ? 'in the bar at the top of Wireshark' : 'in the command line'} with ${keys}, and press Enter.`
    + (state.terminal === 'desk' && !inWireshark && inTerminal ? ' You find its window in the bar at the bottom of the screen.' : '');
  byId('copied').hidden = false;
  clearTimeout(quiet);
  quiet = setTimeout(() => { byId('copied').hidden = true; }, 8000);
}

byId('dig').addEventListener('click', () => {
  taken = true;
  show();
  goTo(0);
  scrollTo(0, 0);
});
byId('call').addEventListener('click', e => {
  if (!e.target.closest('button') && working()) byId('call').classList.toggle('open');
});
byId('stepper').addEventListener('click', e => {
  if (e.target.dataset.step) goTo(+e.target.dataset.step);
});
byId('path').addEventListener('click', e => {
  const line = e.target.closest('.do li');
  if (e.target.matches('.tick-off')) tickOff(line, !line.classList.contains('did'));
  else if (line && e.target.closest('button, a')) tickOff(line, true);
  if (e.target.id === 'check') finish();
});
byId('path').addEventListener('input', e => {
  if (e.target.name === 'answer') e.target.closest('.task').classList.remove('done'); // a new answer has to be checked again
  keepPlace();
});

// Each task is checked by itself, and then says why the answer was right.
byId('path').addEventListener('submit', async e => {
  e.preventDefault();
  const step = path().indexOf(e.target.closest('li.task')), row = path()[step];
  if (row.classList.contains('done') && !state.now.counted) return goOn(step);
  const text = inputs()[step].value, reply = row.querySelector('.reply');
  reply.className = 'reply';
  reply.textContent = '';
  if (!text.trim()) {
    reply.textContent = 'Give an answer first.';
    return;
  }
  if (state.now.counted) {
    row.classList.add('done');
    return goOn(step);
  }
  const said = await send('answer', [['task', step], ['answer', text]]);
  if (!said) return;
  if (said.ok) praise(step, said.yes ?? '');
  else reply.textContent = 'Not yet. Look at the evidence again.';
  goTo(step);
});
function goOn(step) {
  if (step + 1 < path().length) {
    goTo(step + 1);
    byId('path').scrollIntoView({ block: 'nearest' });
  } else finish();
}

// finish hands in all the answers, and lets the lab test the repair.
async function finish() {
  byId('findings').replaceChildren();
  byId('still').textContent = '';
  const findings = await send('check', inputs().map(input => ['answer', input.value]));
  if (!findings || state.now?.solved) return;
  const wrong = findings.findIndex((f, i) => !f.ok && i < inputs().length);
  if (!byId('check')) { // a newer sale can change an earlier answer
    path()[Math.max(0, wrong)].classList.remove('done');
    goTo(Math.max(0, wrong));
    byId('still').textContent = wrong < 0 ? 'Not yet: ' + findings.find(f => !f.ok)?.name : 'Look at this one again. Did you make another sale? Then use the newest one.';
    return;
  }
  byId('findings').replaceChildren(...findings.map(f => {
    const line = make('li', '', f.ok ? 'ok' : '');
    line.append(make('b', f.ok ? 'Yes' : 'Not yet'), make('span', f.name));
    if (f.detail) line.append(make('small', f.detail));
    return line;
  }));
}

// follow asks again and again, but not for a page that nobody is looking at.
async function follow() {
  if (!document.hidden) await refresh();
  setTimeout(follow, 1500);
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
for (const code of document.querySelectorAll('code')) mark(code);
follow();
