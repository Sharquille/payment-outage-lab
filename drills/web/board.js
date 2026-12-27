'use strict';
const byId = id => document.getElementById(id);
let state; // what the lab said last
let said = ''; // the same, as it came
let asked = 0;
let shown = ''; // the drill on the page
let record = false; // the learner's own page is open instead
const changeRecord = 'Why: \nWhat changed: \nEffect on security: \nApproved by: \nHow it was tested, security too: \nHow to get back to a safe state: ';

// goesIn says where a command is typed. The page shows it as a label, see
// style.css.
const goesIn = [
  ['terminal', /^((\.\.\/)?scripts\/|(cat|cd|diff|docker|grep|ls|lsof|nano|nc|nft|openssl|ps|ssh|tail|wget) )/],
  ['wireshark', /^(card|http|icmp|json|tcp|tls)($|\.)/],
  ['router', /^(end$|(\d+ permit|address-family|clear|configure|interface|ip (access-list|prefix-list|tcp)|neighbor|no neighbor|router|show) )/],
];

// rich fills an element with text, and shows `commands` as code.
function rich(element, text) {
  element.replaceChildren(...text.split('`').map((piece, i) => {
    if (i % 2 === 0) return piece;
    const code = document.createElement('code');
    code.textContent = piece;
    code.className = goesIn.find(([, looks]) => looks.test(piece))?.[0] ?? '';
    return code;
  }));
  return element;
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
  for (const text of document.querySelectorAll('.terminal-is')) rich(text, terminalIs(state));
  for (const button of document.querySelectorAll('.open-terminal')) button.hidden = !state.opens;
  byId('folder').textContent = goThere(state);
  byId('reach').hidden = byId('machines').hidden = !state.apart;
  for (const part of document.querySelectorAll('[data-router]')) part.hidden = part.dataset.router !== state.router;
  for (const part of document.querySelectorAll('[data-window]')) part.hidden = (part.dataset.window === 'yes') !== state.window;
  for (const button of document.querySelectorAll('[data-open]')) button.hidden = !state.window;
  byId('nobutton').hidden = state.window;
}

function showRecord(state) {
  const can = state.drills.filter(d => d.can).map(d => d.can);
  byId('record').hidden = !record;
  byId('none').hidden = can.length > 0;
  byId('some').hidden = !can.length;
  if (byId('skills').children.length !== can.length) byId('skills').replaceChildren(...can.map(c => make('li', 'I can ' + c)));
}

// terminalIs says where to find one, which depends on where the lab runs.
function terminalIs(state) {
  const folder = "It opens in the lab's folder.";
  if (state.terminal === 'desk') return `Press Open a terminal, or click Terminal in the bar at the bottom of this screen. ${folder}`;
  if (state.opens) return state.enter ? "Press Open a terminal. The window opens on this computer, and what you type goes to the lab's desk." : `Press Open a terminal. ${folder}`;
  return `On your own computer, open a new terminal window next to this page. Type this there: \`${state.enter || goThere(state)}\``;
}
const goThere = state => 'cd ' + (/^[\w./-]+$/.test(state.folder) ? state.folder : `'${state.folder}'`);

// startAgain is what to do when this page gets no answer any more.
const startAgain = {
  here: 'start it again with scripts/drills.sh',
  docker: 'start the lab in Docker again',
  desk: 'stop desk on the map in EVE-NG and start it again',
  away: 'start scripts/eve.sh again',
};

// ask makes the place to answer one question, with its reading first.
function askOne(q) {
  const box = make('div', '', q.title ? 'step' : '');
  if (q.title) box.append(make('h4', q.title));
  if (q.read) box.append(make('p', q.read));
  const label = make('label', q.ask);
  const input = document.createElement(q.choices ? 'select' : 'input');
  if (q.choices) {
    input.append(new Option('Choose', ''), ...q.choices.map(c => new Option(c)));
  } else {
    input.autocomplete = 'off';
  }
  input.name = 'answer';
  label.append(input);
  box.append(label);
  return box;
}

function showDrill(state) {
  const now = state.now;
  byId('welcome').hidden = !!now || !!state.busy || record;
  byId('drill').hidden = !now || record;
  if (!now) {
    shown = '';
    return;
  }
  const row = state.drills.find(d => d.id === now.id) || { track: 'Surprise', level: 'Find out', title: 'Mystery drill' };
  if (shown !== now.complaint) {
    shown = now.complaint;
    byId('findings').replaceChildren();
    byId('saved').textContent = '';
    byId('update').value = '';
    byId('tell').hidden = true;
    byId('change').value = changeRecord;
    byId('kept').textContent = '';
    byId('filter').value = '';
    byId('score').textContent = '';
    for (const details of document.querySelectorAll('#alarm details, #changed details')) details.open = false;
    byId('questions').replaceChildren(...now.questions.map(askOne));
    // In a lesson the steps lead, and the tools are there to look things up.
    byId(now.lesson ? 'look' : 'learned').before(byId('check'));
    byId('checking').textContent = now.lesson ? 'Steps' : 'Check your work';
    byId('ended').textContent = now.lesson ? 'Done. What to remember' : 'Solved. What it was';
    byId('writing').textContent = now.lesson ? 'Put it in your own words' : 'Write the update';
    byId('write').textContent = now.lesson
      ? 'Explain it to a friend who knows nothing about payments, in two or three sentences.'
      : 'Write two or three sentences to the person who complained. Say what happened, what it means for them, and what comes next.';
    scrollTo(0, 0);
  }
  byId('kind').textContent = `${row.track}. ${row.level}`;
  byId('title').textContent = row.title;
  byId('complaint').textContent = now.complaint;
  byId('urgent').hidden = now.lesson;
  for (const button of byId('urgent').querySelectorAll('button')) {
    button.setAttribute('aria-pressed', String(!!now.urgency && now.urgency.given === button.dataset.level));
  }
  byId('verdict').textContent = !now.urgency ? ''
    : `${now.urgency.given === now.urgency.ours ? 'We agree' : `We would say: ${now.urgency.ours}`}. ${now.urgency.why}`;
  byId('resting').hidden = !now.resting;
  byId('till').href = state.till;
  byId('report').href = state.till + 'report.html';
  byId('switch').hidden = !now.report;
  if (now.report) byId('switch').href = now.report;
  byId('to-check').textContent = now.lesson ? 'the steps' : 'check your work';
  if (!state.busy) {
    const rows = now.parts.map(part => {
      const line = make('tr');
      const button = make('button', 'Restart');
      button.type = 'button';
      button.dataset.part = part.id;
      button.setAttribute('aria-label', 'Restart: ' + part.title);
      const last = make('td');
      last.append(button);
      line.append(make('td', part.title), make('td', part.running ? 'Program is running' : 'Program has stopped', part.running ? '' : 'stopped'), last);
      return line;
    });
    const table = make('table');
    table.append(...rows);
    if (table.innerHTML !== byId('parts').innerHTML) byId('parts').replaceChildren(...rows);
  }
  const views = now.views || [];
  byId('where').hidden = !views.length;
  if (byId('at').children.length !== views.length + 1) {
    byId('at').replaceChildren(new Option('every machine, each connection once', ''), ...views.map(name => new Option(name, name)));
    pickView();
  }
  byId('nopackets').textContent = now.no_packets ? `Packets aren't being recorded: ${now.no_packets}` : '';
  if (byId('hints').children.length !== now.hints.length) {
    byId('hints').replaceChildren(...now.hints.map(h => make('li', h)));
  }
  byId('hint').textContent = now.hints_left ? `Show a hint (${now.hints_left} left)` : 'No more hints';
  byId('learned').hidden = !now.solved;
  if (now.solved) {
    for (const id of ['cause', 'work', 'study', 'explain', 'tell']) byId(id).textContent = now.learned[id];
    const refs = now.references || [];
    byId('refs').hidden = !refs.length;
    byId('references').replaceChildren(...refs.map(ref => {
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
  }
  for (const button of byId('drill').querySelectorAll('button')) button.disabled = !!state.busy;
  byId('hint').disabled = !!state.busy || !now.hints_left;
  for (const button of byId('urgent').querySelectorAll('button')) button.disabled = !!state.busy || !!now.urgency;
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
  showDrill(state);
}

byId('list').addEventListener('click', e => {
  const button = e.target.closest('button');
  if (!button) return;
  record = false;
  send('start', [['id', button.dataset.id]]);
});
byId('surprise').addEventListener('click', () => {
  record = false;
  send('start');
});
byId('again').addEventListener('click', () => send('start', [['id', 'again']]));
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
byId('alarm').addEventListener('submit', async e => {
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
for (const button of document.querySelectorAll('.open-terminal')) button.addEventListener('click', () => send('terminal'));
byId('parts').addEventListener('click', e => {
  if (e.target.dataset.part) send('restart', [['part', e.target.dataset.part]]);
});
function pickView() {
  const at = byId('at').value;
  byId('twice').hidden = !at.startsWith('provider-');
  for (const link of byId('packets').querySelectorAll('a[download][href^=packets]')) {
    link.href = 'packets?at=' + at + (link.dataset.keys ? '&keys=yes' : '');
  }
}
byId('at').addEventListener('change', pickView);
byId('packets').addEventListener('click', async e => {
  if (e.target.dataset.open === undefined) return;
  const saved = await send('wireshark', [['keys', e.target.dataset.open], ['at', byId('at').value]]);
  if (saved) rich(byId('saved'), 'Saved as `' + saved + '`');
});
byId('check').addEventListener('submit', async e => {
  e.preventDefault();
  const answers = [...document.querySelectorAll('[name=answer]')].map(input => ['answer', input.value]);
  byId('findings').replaceChildren();
  const findings = await send('check', answers);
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
follow();
