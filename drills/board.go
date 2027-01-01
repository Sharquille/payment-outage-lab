package drills

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"payment-outage-lab/safefile"
	"payment-outage-lab/window"
)

//go:embed web
var web embed.FS

// Board is the page people use to pick a drill, get hints and check their fix.
type Board struct {
	root     string // the project folder
	lab      *lab
	progress string
	mu       sync.Mutex  // held while the lab changes
	unused   *time.Timer // stops a drill that nobody uses

	view    sync.Mutex // guards the rest
	busy    string
	steps   int // of the job it is busy with, if they can be counted
	done    int
	drill   *drill
	run     *run
	began   time.Time
	hints   int
	urgency string // the learner's own call
	mystery bool   // a surprise keeps its name until it is solved
	solved  bool
	resting bool // stopped, because nobody used it
	past    map[string]record
}

// record is what the learner did with one drill.
type record struct {
	Solved  time.Time `json:"solved"`
	Hints   int       `json:"hints"`
	Minutes int       `json:"minutes"`

	Complaint string `json:"complaint,omitempty"`
	Urgency   string `json:"urgency,omitempty"`
	Update    string `json:"update,omitempty"` // what the learner wrote to the person who complained
	Change    string `json:"change,omitempty"` // the learner's record of the repair
	Alarm     string `json:"alarm,omitempty"`  // a filter that caught everything

	// The amounts in a complaint are new every time, so each text keeps its own.
	UpdateOn string `json:"update_on,omitempty"`
	ChangeOn string `json:"change_on,omitempty"`
}

// New prepares a board. It works in root/drill-lab, which every drill empties.
func New(root string, ports Ports, place place) (*Board, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	b := &Board{
		root: root, progress: filepath.Join(root, "drill-progress.json"), past: map[string]record{},
		lab: &lab{dir: filepath.Join(root, "drill-lab"), bin: filepath.Join(root, "bin"), ports: ports, place: place},
	}
	if err := safefile.Read(b.progress, &b.past); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("drill-progress.json: %w", err)
	}
	if err := b.lab.empty(); err != nil { // so a terminal can open there before the first drill
		return nil, err
	}
	b.unused = time.AfterFunc(idleLimit, b.rest)
	return b, nil
}

// rest stops the programs and the recorder of a drill that was left open. What
// they wrote stays, and so does the page.
func (b *Board) rest() {
	err := b.change("Stopping a case that nobody uses", func() error {
		if b.drill == nil {
			return nil
		}
		b.run.stopAll()
		b.view.Lock()
		defer b.view.Unlock()
		b.resting = true
		return nil
	})
	if err != nil {
		b.unused.Reset(idleLimit)
	}
}

var errResting = errors.New("the lab has stopped this one, because nobody used it. Start it again first")

// Ready reports whether the lab can start. Machines may still be starting, and
// the page waits for them.
func (b *Board) Ready(ctx context.Context) error {
	m, apart := b.lab.place.(*machines)
	if !apart {
		return b.lab.free()
	}
	waiting := "Waiting for the machines. The two routers need a few minutes after you start them in EVE-NG."
	if m.docker {
		waiting = "Waiting for the machines. This takes a few seconds."
		if err := m.relayPages(b.lab.ports); err != nil {
			return err
		}
	}
	b.mu.Lock()
	b.say(waiting, len(labMachines)+len(routers))
	go func() {
		defer b.mu.Unlock()
		defer b.finished()
		if err := m.ready(ctx, b.step); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "drills:", err)
		}
	}()
	return nil
}

// offered are the drills that this place can run.
func (b *Board) offered() (list []*drill) {
	_, apart := b.lab.place.(*machines)
	for i := range all {
		if apart || !all[i].network {
			list = append(list, &all[i])
		}
	}
	return list
}

// Close stops every program the board started, and deletes the drill's files. The
// learner's record and saved recordings are elsewhere.
func (b *Board) Close() {
	b.unused.Stop()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run != nil {
		b.run.stopAll()
	}
	if err := os.RemoveAll(b.lab.dir); err != nil {
		fmt.Fprintln(os.Stderr, "drills:", err)
	}
}

var errBusy = errors.New("wait until the lab has finished what it is doing")

// change runs one job at a time, and shows what it is while it lasts.
func (b *Board) change(what string, job func() error) error {
	if !b.mu.TryLock() {
		return errBusy
	}
	defer b.mu.Unlock()
	b.say(what, 0)
	defer b.finished()
	return job()
}

// say shows what the lab is doing, and in how many steps. 0 is for a job whose
// steps can't be counted.
func (b *Board) say(what string, steps int) {
	b.view.Lock()
	defer b.view.Unlock()
	b.busy, b.steps, b.done = what, steps, 0
}

func (b *Board) step() {
	b.view.Lock()
	defer b.view.Unlock()
	b.done++
}

func (b *Board) finished() {
	b.view.Lock()
	defer b.view.Unlock()
	b.busy = ""
}

// start sets up a drill. An empty id picks one that isn't solved yet, and
// "again" is the one that is open.
func (b *Board) start(id string) error {
	const what = "Setting up. This can take a minute."
	return b.change(what, func() error {
		b.view.Lock()
		past := b.past // remember makes a new one, so this one stays as it is
		mystery := id == ""
		if id == "again" && b.drill != nil {
			id, mystery = b.drill.id, b.mystery && !b.solved
		}
		b.view.Unlock()
		var choice []*drill
		for _, d := range b.offered() {
			if _, done := past[d.id]; d.id == id || id == "" && !done && !d.lesson {
				choice = append(choice, d)
			}
		}
		if len(choice) == 0 {
			if id != "" {
				return fmt.Errorf("there is no drill called %q", id)
			}
			for _, d := range b.offered() { // everything is solved, so practise any of them
				if !d.lesson {
					choice = append(choice, d)
				}
			}
		}
		d := choice[rand.IntN(len(choice))]
		if b.run != nil {
			b.run.stopAll()
		}
		r := &run{lab: b.lab, facts: map[string]string{}}
		b.view.Lock()
		b.drill, b.run = nil, r
		b.view.Unlock()
		b.say(what, len(d.parts())+3)
		if err := r.setUp(d, b.step); err != nil {
			r.stopAll()
			return err
		}
		b.view.Lock()
		defer b.view.Unlock()
		b.drill, b.began, b.hints, b.urgency, b.mystery, b.solved, b.resting = d, time.Now(), 0, "", mystery, false, false
		return nil
	})
}

// setUp takes a step for each part and three more. They are the same three for
// every drill, so the page's bar doesn't show what a drill does to the lab.
func (r *run) setUp(d *drill, step func()) error {
	if err := r.prepare(d.parts()); err != nil {
		return err
	}
	step()
	if d.breakIt != nil {
		if err := d.breakIt(r); err != nil {
			return err
		}
	}
	step()
	r.record()
	for _, name := range r.names {
		if err := r.start(name); err != nil {
			return err
		}
		step()
	}
	if d.happen != nil {
		if !until(20*time.Second, r.online) {
			return errors.New("the lab didn't come up. Look in drill-lab/logs")
		}
		if err := d.happen(r); err != nil {
			return err
		}
	}
	step()
	return nil
}

func (b *Board) check(answers []string) (findings []finding, err error) {
	err = b.change("Checking", func() error {
		if b.drill == nil {
			return errors.New("start a lesson or case first")
		}
		if b.resting {
			return errResting
		}
		var solved bool
		findings, solved = b.drill.check(b.run, answers)
		if !solved {
			return nil
		}
		b.view.Lock()
		defer b.view.Unlock()
		if _, again := b.past[b.drill.id]; !again { // the first time counts
			if err := b.remember(record{
				Solved: time.Now().UTC(), Hints: b.hints, Minutes: int(time.Since(b.began).Minutes()),
				Complaint: b.run.fill(b.drill.complaint), Urgency: b.urgency,
			}); err != nil {
				return err
			}
		}
		b.solved = true
		return nil
	})
	return findings, err
}

// answer checks one task.
func (b *Board) answer(task, text string) (t told, err error) {
	err = b.change("Checking", func() error {
		if b.drill == nil {
			return errors.New("start a lesson or case first")
		}
		if b.resting {
			return errResting
		}
		i, err := strconv.Atoi(task)
		if err != nil {
			return errors.New("there is no such task")
		}
		t, err = b.drill.one(b.run, i, text)
		return err
	})
	return t, err
}

// remember saves the record of the current drill, first on the disk.
func (b *Board) remember(done record) error {
	past := maps.Clone(b.past)
	past[b.drill.id] = done
	if err := safefile.Write(b.progress, past); err != nil {
		return err
	}
	b.past = past
	return nil
}

// call notes how urgent the learner thinks it is. Only the first call counts.
func (b *Board) call(level string) error {
	b.view.Lock()
	defer b.view.Unlock()
	if b.drill == nil || b.drill.lesson || !validCall(level) {
		return errors.New("that isn't a choice here")
	}
	if b.urgency == "" {
		b.urgency = level
	}
	return nil
}

const maxUpdate = 2000

// keep adds to the record of the drill that was just solved. It passes on the
// complaint, as it was this time.
func (b *Board) keep(change func(done *record, complaint string)) error {
	b.view.Lock()
	defer b.view.Unlock()
	if b.drill == nil || !b.solved {
		return errors.New("solve it first")
	}
	done := b.past[b.drill.id]
	change(&done, b.run.fill(b.drill.complaint))
	return b.remember(done)
}

// tryAlarm tests a learner's filter, and keeps it if it catches everything.
func (b *Board) tryAlarm(r *http.Request, filter string) (s score, err error) {
	err = b.change("Trying your alarm on the recording", func() error {
		if b.drill == nil || !b.solved || goals[b.drill.id].Alarm == nil {
			return errors.New("solve it first")
		}
		if s, err = b.run.try(r.Context(), goals[b.drill.id].Alarm, filter); err != nil || !s.perfect() {
			return err
		}
		return b.keep(func(done *record, _ string) { done.Alarm = strings.TrimSpace(filter) })
	})
	return s, err
}

func (b *Board) restart(name string) error {
	return b.change("Restarting", func() error {
		if b.drill == nil {
			return errors.New("start a lesson or case first")
		}
		if !slices.Contains(b.run.names, name) {
			return errors.New("there is no such part")
		}
		if b.resting {
			return errResting
		}
		return b.run.restart(name)
	})
}

// openWireshark keeps a copy in captures, so the next drill can't erase it.
func (b *Board) openWireshark(r *http.Request, machine string, keys bool) (saved string, err error) {
	err = b.change("Opening Wireshark", func() error {
		if b.drill == nil {
			return errors.New("start a lesson or case first")
		}
		file, err := b.lab.recording(r.Context(), machine, keys)
		if err != nil {
			return err
		}
		saved = filepath.Join("captures", b.fileName(file, machine))
		if err := safefile.Folder(filepath.Join(b.root, "captures")); err != nil {
			return err
		}
		if err := copyFile(filepath.Join(b.root, saved), file); err != nil {
			return err
		}
		if out, err := exec.Command(filepath.Join(b.root, "scripts", "wireshark.sh"), filepath.Join(b.root, saved)).CombinedOutput(); err != nil {
			return fmt.Errorf("saved as %s, but Wireshark didn't open: %s", saved, out)
		}
		return nil
	})
	return saved, err
}

// terminalIn returns what opens a window to type in, or nil if this computer has
// none that we know. Its lines start with the name of the machine: desk on the
// desk, and lab on the learner's own computer.
func (b *Board) terminalIn(dir string) func() error {
	const lab = `lab:\W\$ `
	if runtime.GOOS == "darwin" {
		return func() error {
			return window.Terminal("cd '" + strings.ReplaceAll(dir, "'", `'\''`) + "' && PS1='" + lab + "' exec sh")
		}
	}
	if os.Getenv("DISPLAY") == "" {
		return nil
	}
	command := []string{"x-terminal-emulator", "-e", "bash", "--norc"} // Debian and Ubuntu
	if where, _ := b.lab.place.terminal(b.lab); where == "desk" {
		command = []string{"lxterminal", "-l", "--working-directory=" + dir}
	}
	if _, err := exec.LookPath(command[0]); err != nil {
		return nil
	}
	return func() error {
		cmd := exec.Command(command[0], command[1:]...)
		// In a group of its own, so Ctrl-C for the lab doesn't close it.
		cmd.Dir, cmd.Env, cmd.SysProcAttr = dir, append(os.Environ(), "PS1="+lab), &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
}

func (b *Board) openTerminal() error {
	open := b.terminalIn(b.lab.dir)
	if open == nil {
		return errors.New("the lab can't open a terminal here. The page shows how you can")
	}
	return open()
}

// copyFile copies a recording bit by bit, because it can be larger than the
// memory of a small machine.
func copyFile(to, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// fileName doesn't name the fault: the drill's id is only its complaint.
func (b *Board) fileName(file, machine string) string {
	name := b.drill.id
	if b.mystery && !b.solved {
		name = "mystery"
	}
	if machine != "" {
		name += "-" + machine
	}
	return name + "-" + time.Now().Format("20060102-150405") + filepath.Ext(file)
}

// state is all the page may know. Answers, causes and unread hints stay here.
func (b *Board) state() any {
	b.view.Lock()
	defer b.view.Unlock()
	type row struct {
		ID    string  `json:"id"`
		Track string  `json:"track"`
		Level string  `json:"level"`
		Title string  `json:"title"`
		Done  *record `json:"done,omitempty"`
		Can   string  `json:"can,omitempty"` // once it is solved
	}
	type shownPart struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Running bool   `json:"running"`
	}
	type urgency struct {
		Given string `json:"given"`
		Ours  string `json:"ours"`
		Why   string `json:"why"`
	}
	type shownAlarm struct {
		Ask     string `json:"ask"`
		Caught  bool   `json:"caught"`
		Example string `json:"example"`
		Why     string `json:"why"`
	}
	type now struct {
		ID         string      `json:"id"`
		Began      int64       `json:"began"`
		Complaint  string      `json:"complaint"`
		You        string      `json:"you,omitempty"`
		From       string      `json:"from,omitempty"`
		Fix        string      `json:"fix,omitempty"`
		Road       []string    `json:"road"` // the parts that a sale passes
		Tools      []string    `json:"tools"`
		Papers     []paper     `json:"papers,omitempty"`
		Repair     bool        `json:"repair"`
		Counted    bool        `json:"counted"` // only the last check says how many are right
		Questions  []question  `json:"questions"`
		Lesson     bool        `json:"lesson"`
		Mystery    bool        `json:"mystery"`
		Resting    bool        `json:"resting"`
		Urgency    *urgency    `json:"urgency,omitempty"`
		Hints      []string    `json:"hints"`
		HintsLeft  int         `json:"hints_left"`
		Parts      []shownPart `json:"parts"`
		Report     string      `json:"report,omitempty"`
		NoPackets  string      `json:"no_packets,omitempty"`
		Views      []string    `json:"views,omitempty"` // machines with a recording of their own
		Solved     bool        `json:"solved"`
		Learned    *learned    `json:"learned,omitempty"`
		References []reference `json:"references,omitempty"`
		Changes    bool        `json:"changes"` // the repair needs a change record
		Alarm      *shownAlarm `json:"alarm,omitempty"`
	}
	state := struct {
		Busy   string `json:"busy"`
		Steps  int    `json:"steps"` // 0 if they can't be counted
		Done   int    `json:"done"`
		Folder string `json:"folder"`
		Apart  bool   `json:"apart"`  // every part has its own machine
		Router string `json:"router"` // cisco or linux, if there are routers
		Window bool   `json:"window"` // Wireshark can open here
		// Where the terminal is, see place. cmd/eve changes these three.
		Terminal string `json:"terminal"`
		Opens    bool   `json:"opens"` // the page's button can open it
		Enter    string `json:"enter"`

		Till   string `json:"till"`
		Drills []row  `json:"drills"`
		Now    *now   `json:"now,omitempty"`
	}{Busy: b.busy, Steps: b.steps, Done: b.done, Folder: b.lab.dir, Till: b.lab.till("/"), Window: runtime.GOOS == "darwin" || os.Getenv("DISPLAY") != ""}
	state.Terminal, state.Enter = b.lab.place.terminal(b.lab)
	state.Opens = b.terminalIn(b.lab.dir) != nil
	if m, apart := b.lab.place.(*machines); apart {
		state.Apart, state.Router = true, m.routerKind()
	}
	for _, d := range b.offered() {
		r := row{ID: d.id, Track: d.track, Level: d.level, Title: d.title}
		if done, ok := b.past[d.id]; ok {
			r.Done, r.Can = &done, goals[d.id].Can
		}
		state.Drills = append(state.Drills, r)
	}
	if d := b.drill; d != nil {
		s := scenes[d.id]
		papers := slices.Clone(s.Papers)
		for i := range papers {
			papers[i].Text = b.run.fill(papers[i].Text)
		}
		n := &now{
			You: s.You, Fix: b.run.fill(s.Fix), Road: d.road(), Counted: d.counted, Tools: s.Tools, Papers: papers, Repair: !s.OnlyAnswers,
			ID: d.id, Began: b.began.UnixMilli(), Complaint: b.run.fill(d.complaint), Questions: []question{}, Hints: []string{}, Parts: []shownPart{},
			Lesson: d.lesson, Mystery: b.mystery && !b.solved, Resting: b.resting,
			Views: b.lab.place.views(b.lab), HintsLeft: len(d.hints) - b.hints, NoPackets: b.lab.notRecording(), Solved: b.solved,
		}
		if n.Mystery {
			n.ID = "mystery"
		}
		if s.From != "" {
			n.From = s.From + ". " + s.When
		}
		if b.urgency != "" {
			n.Urgency = &urgency{b.urgency, goals[d.id].Urgent, goals[d.id].Why}
		}
		for _, q := range d.questions {
			q.Title, q.Read, q.More, q.Ask = b.run.fill(q.Title), b.run.fill(q.Read), b.run.fill(q.More), b.run.fill(q.Ask)
			q.Do = slices.Clone(q.Do)
			for i := range q.Do {
				q.Do[i] = b.run.fill(q.Do[i])
			}
			n.Questions = append(n.Questions, q)
		}
		for i, h := range d.hints[:b.hints] {
			if other := linuxHints[d.id][i]; other != "" && state.Router == "linux" {
				h = other
			}
			n.Hints = append(n.Hints, b.run.fill(h))
		}
		if b.busy == "" { // parts only change while the board is busy
			for _, name := range b.lab.names {
				// One that has stopped has to be started again, whatever the case is about.
				if running := b.lab.parts[name].running(); !running || slices.Contains(s.Parts, name) {
					n.Parts = append(n.Parts, shownPart{name, programs[name].title, running})
				}
			}
		}
		if slices.Contains(d.parts(), switchPart) {
			n.Report = b.lab.report()
		}
		if b.solved {
			told := d.learned
			for _, text := range []*string{&told.Cause, &told.Work, &told.Study, &told.Tell, &told.Explain, &told.Pro} {
				*text = b.run.fill(*text)
			}
			n.Learned, n.References, n.Changes = &told, goals[d.id].references(), goals[d.id].changes()
			if a := goals[d.id].Alarm; a != nil {
				n.Alarm = &shownAlarm{b.run.fill(a.Ask), b.past[d.id].Alarm != "", b.run.fill(a.Example), a.Why}
			}
		}
		state.Now = n
	}
	return state
}
