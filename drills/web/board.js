'use strict';
const byId = id => document.getElementById(id);
let state; // what the lab said last
let said = ''; // the same, as it came
let asked = 0;
let shown = 0; // when the lesson or case on the page began
let at = 0; // its open step
let home = false; // the list is open instead
let record = false; // the learner's own page is open instead
let inTerminal = false; // the learner has opened one from here
const changeRecord = 'Why: \nWhat changed: \nEffect on security: \nApproved by: \nHow it was tested, security too: \nHow to get back to a safe state: ';

// goesIn says where a command is typed. The page shows it as a label, see
// style.css.
const goesIn = [
  ['terminal', /^(\.\.\/scripts\/|(cat|cd|cp|diff|docker|grep|ls|lsof|nano|nc|nft|openssl|ps|sha256sum|ssh|tail|wget) )/],
  ['wireshark', /^(card|http|icmp|json|tcp|tls)($|\.)/],
  ['router', /^(end$|(\d+ permit|address-family|clear|configure|interface|ip (access-list|prefix-list|tcp)|neighbor|no neighbor|router|show) )/],
];

// rich fills an element with text. It shows `commands` as code, and [[till]] and
// the like as the button that opens it.
function rich(element, text) {
  element.replaceChildren(...text.split('`').flatMap((piece, i) => {
    if (i % 2 === 0) return piece.split(/\[\[(\w+)\]\]/).flatMap((part, n) => (n % 2 ? door(part) : part));
    const code = document.createElement('code');
    code.textContent = piece;
    mark(code);
    return code;
  }));
  return element;
}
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
    const button = make('button', inTerminal ? 'Open another one' : 'Open the command line', 'open-terminal');
    button.type = 'button';
    return inTerminal ? ['Go to your command line. ', button] : button;
  }
  if (to === 'packets' && state.window) {
    const button = make('button', 'Open in Wireshark');
    button.type = 'button';
    button.dataset.open = '';
    return button;
  }
  const [id, text] = { till: ['till', 'Open the card terminal'], report: ['report', "Open the sales report"], switch: ['switch', 'Open the switch report'], shop: ['shop', 'Open the web shop'], packets: ['', 'Download the packets'] }[to];
  const link = make('a', text, 'button');
  if (id) {
    link.href = byId(id).href;
    link.target = byId(id).target;
    return link;
  }
  link.href = 'packets';
  link.download = '';
  return [link, ...make('span', ' Then, in the project\'s folder on your own computer, type `scripts/wireshark.sh`. It opens your newest download.').childNodes];
}
const make = (tag, text = '', look = '') => {
  const element = document.createElement(tag);
  if (look) element.className = look;
  return rich(element, text);
};

async function send(path, fields = []) {
  byId('problem').textContent = '';
  const answer = fetch('api/' + path, { method: 'POST', body: new URLSearchParams(fields) });
  setTimeout(refresh, 100);
  try {
    const reply = await answer;
    if (!reply.ok) throw new Error(await reply.text());
    return await reply.json();
  } catch (problem) {
    byId('problem').textContent = problem.message;
  } finally {
    await refresh();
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
  const early = !now.lesson && !now.urgency && !now.solved;
  byId('later').hidden = !early;
  byId('kit').hidden = early;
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
  byId('logs').hidden = !now.parts?.length;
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

// answer makes the place to answer one question.
function answer(q) {
  const label = make('label', q.ask);
  const input = document.createElement(q.choices ? 'select' : 'input');
  if (q.choices) {
    input.append(new Option('Choose', ''), ...q.choices.map(c => new Option(c)));
  } else {
    input.autocomplete = 'off';
  }
  input.name = 'answer';
  label.append(input);
  return label;
}

// ofCase is one question of a case. They all stand under Find the cause.
function ofCase(q) {
  const box = make('div', '', 'question');
  if (q.title) box.append(make('h4', q.title));
  if (q.read) box.append(make('p', q.read));
  box.append(answer(q));
  return box;
}

// ofLesson is one step of a lesson: why, what to do, and a question to go on.
function ofLesson(q) {
  const step = make('li', '', 'lesson');
  const title = make('h3');
  const button = make('button', q.title);
  button.type = 'button';
  title.append(button);
  const body = make('form', '', 'body');
  body.append(make('p', q.read));
  if (q.more) {
    const more = make('details');
    more.append(make('summary', 'Good to know'), make('p', q.more));
    body.append(more);
  }
  body.append(make('ol', '', 'do'), answer(q), make('button', 'Check', 'go'), make('p', '', 'reply'));
  body.lastChild.setAttribute('role', 'status');
  step.append(title, body);
  return step;
}

const path = () => [...byId('path').children].filter(step => !step.hidden);
const inputs = () => [...document.querySelectorAll('[name=answer]')];

// goTo opens one step and closes the others. -1 closes them all.
function goTo(step) {
  at = step;
  const saleID = inputs().map(input => input.value.trim().toUpperCase()).find(text => /^[A-Z0-9]{12}$/.test(text));
  path().forEach((row, i) => {
    row.querySelector('.body').hidden = i !== at;
    row.querySelector('h3 button').setAttribute('aria-expanded', String(i === at));
    const actions = row.querySelector('.do');
    if (actions && i === at) actions.replaceChildren(...(state.now.questions[i].do || []).map(text => make('li', saleID ? text.replace('<sale ID>', saleID).replace(' with the ID of your own sale', '') : text)));
  });
  keepPlace();
}

// keepPlace remembers where the learner is, for when the page is loaded again.
function keepPlace() {
  const done = path().map(step => step.classList.contains('done'));
  sessionStorage.setItem('place', JSON.stringify({ shown, at, done, answers: inputs().map(input => input.value) }));
}

// lay puts a new lesson or case on the page.
function lay(now) {
  const kept = JSON.parse(sessionStorage.getItem('place') || '{}');
  shown = now.began;
  byId('findings').replaceChildren();
  byId('saved').textContent = '';
  byId('update').value = '';
  byId('tell').hidden = true;
  byId('change').value = changeRecord;
  byId('kept').textContent = '';
  byId('filter').value = '';
  byId('score').textContent = '';
  for (const details of byId('drill').querySelectorAll('details')) details.open = false;
  byId('logs').open = byId('packets').open = byId('codes').open = !now.lesson; // in a lesson, each step has what it needs
  for (const step of [...byId('path').children]) {
    step.classList.remove('done');
    if (step.className === 'lesson') step.remove();
    else step.hidden = now.lesson;
  }
  byId('questions').replaceChildren(...(now.lesson ? [] : now.questions.map(ofCase)));
  byId('find').textContent = now.find;
  rich(byId('begin'), now.start);
  byId('dig').textContent = 'Next: ' + now.find[0].toLowerCase() + now.find.slice(1);
  byId('onwards').textContent = now.repair ? 'Next: repair it' : 'Next: check your answers';
  byId('last').textContent = now.repair ? 'Repair it, and check' : 'Check your answers';
  byId('how').textContent = now.repair ? 'Change one thing at a time, and restart that part. The lab then makes its own sales to see if it works.' : 'There is nothing to repair here. The lab compares your answers with what really happened.';
  if (now.lesson) byId('path').append(...now.questions.map(ofLesson));
  byId('ended').textContent = now.lesson ? 'Done. What to remember' : 'Solved. What it was';
  byId('writing').textContent = now.lesson ? 'Put it in your own words' : 'Write the update';
  byId('write').textContent = now.lesson
    ? 'Explain it to a friend who knows nothing about payments, in two or three sentences.'
    : 'Write two or three sentences to the person who complained. Say what happened, what it means for them, and what comes next.';
  if (kept.shown === shown) {
    inputs().forEach((input, i) => { input.value = kept.answers[i] ?? ''; });
    path().forEach((step, i) => step.classList.toggle('done', !!kept.done[i]));
  }
  goTo(now.solved ? -1 : kept.shown === shown ? kept.at : 0);
  scrollTo(0, 0);
}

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
  byId('next-is').textContent = back ? `You are in the middle of: ${next?.title ?? 'a surprise'}.`
    : next ? `${next.level}: ${next.title}.` : 'You have solved everything. Pick any one to do it again, or let us surprise you.';
}

function showDrill(state) {
  const now = state.now;
  if (!now) {
    shown = 0;
    return;
  }
  const row = state.drills.find(d => d.id === now.id) || { track: 'Surprise', level: 'Find out', title: 'Mystery case' };
  byId('till').href = state.till;
  byId('report').href = state.till + 'report.html';
  if (now.report) byId('switch').href = now.report;
  byId('shop').href = state.till + 'shop/';
  if (shown !== now.began) lay(now);
  byId('kind').textContent = `${row.track}. ${row.level}`;
  byId('title').textContent = row.title;
  byId('complaint').textContent = now.complaint;
  byId('you').textContent = now.you ?? '';
  byId('from').textContent = now.from ?? '';
  for (const button of byId('urgent').querySelectorAll('[data-level]')) {
    button.setAttribute('aria-pressed', String(!!now.urgency && now.urgency.given === button.dataset.level));
  }
  byId('urgent').classList.toggle('done', !!now.urgency);
  byId('dig').hidden = !now.urgency;
  byId('verdict').textContent = !now.urgency ? ''
    : `${now.urgency.given === now.urgency.ours ? 'We agree' : `We would say: ${now.urgency.ours}`}. ${now.urgency.why}`;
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
      line.append(name, make('td', `\`tail logs/${part.id}.log\` \`nano settings/${part.id}.conf\``), last);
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
  byId('help').hidden = now.solved;
  if (now.solved && byId('learned').hidden) {
    for (const step of path()) step.classList.add('done');
    goTo(-1);
  }
  byId('learned').hidden = !now.solved;
  if (now.solved) {
    for (const id of ['cause', 'work', 'study', 'explain', 'tell']) byId(id).textContent = now.learned[id];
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
  if (button?.classList.contains('open-terminal')) {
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

byId('path').addEventListener('click', e => {
  const button = e.target.closest('h3 button, .on');
  if (!button) return;
  const step = path().indexOf(button.closest('li'));
  if (button.matches('.on')) path()[step].classList.add('done');
  goTo(button.matches('.on') ? step + 1 : step === at ? -1 : step);
  path()[at]?.scrollIntoView({ block: 'nearest' });
});
byId('path').addEventListener('input', keepPlace);

// A lesson checks one step, and opens the next.
byId('path').addEventListener('submit', async e => {
  e.preventDefault();
  const step = path().indexOf(e.target.closest('li'));
  const reply = i => path()[i].querySelector('.reply');
  reply(step).textContent = '';
  const findings = await send('check', inputs().map(input => ['answer', input.value]));
  if (!findings) return;
  const mine = findings[step] ?? findings[0];
  if (!mine.ok) {
    path()[step].classList.remove('done');
    reply(step).textContent = 'Not yet. ' + mine.detail.replace('Not right. ', '');
    return;
  }
  path()[step].classList.add('done');
  if (state.now?.solved) return;
  let next = path().findIndex(row => !row.classList.contains('done'));
  if (next === -1) { // a newer sale has changed an earlier answer
    next = findings.findIndex(finding => !finding.ok);
    path()[next].classList.remove('done');
    reply(next).textContent = 'This was right before. Did you make another sale? Then use the newest one.';
  }
  goTo(next);
  path()[next].scrollIntoView({ block: 'nearest' });
});

byId('check').addEventListener('click', async () => {
  byId('findings').replaceChildren();
  const findings = await send('check', inputs().map(input => ['answer', input.value]));
  if (!findings) return;
  byId('findings').replaceChildren(...findings.map(f => {
    const line = make('li', '', f.ok ? 'ok' : '');
    line.append(make('b', f.ok ? 'Yes' : 'Not yet'), make('span', f.name));
    if (f.detail) line.append(make('small', f.detail));
    return line;
  }));
});

// follow asks again and again, but not for a page that nobody is looking at.
async function follow() {
  if (!document.hidden) await refresh();
  setTimeout(follow, 1500);
}
document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
for (const code of document.querySelectorAll('code')) mark(code);
follow();
