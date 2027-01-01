package drills

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"payment-outage-lab/cardmsg"
)

// pageOf opens the board as a browser would.
func pageOf(t *testing.T, b *Board) (get func(path string, into any) string, post func(path string, form url.Values) string) {
	t.Helper()
	page := httptest.NewServer(b.Handler())
	t.Cleanup(page.Close)
	read := func(resp *http.Response, err error, into any) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return strings.TrimSpace(string(body))
		}
		if into != nil {
			if err := json.Unmarshal(body, into); err != nil {
				t.Fatal(err)
			}
		}
		return ""
	}
	get = func(path string, into any) string {
		t.Helper()
		resp, err := http.Get(page.URL + path)
		return read(resp, err, into)
	}
	post = func(path string, form url.Values) string {
		t.Helper()
		resp, err := http.PostForm(page.URL+path, form)
		return read(resp, err, nil)
	}
	return get, post
}

func TestMessagesAreReadFromTheRecording(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("read-a-message"); err != nil {
		t.Fatal(err)
	}
	if why := b.lab.notRecording(); why != "" {
		t.Skip(why)
	}
	get, _ := pageOf(t, b)
	var all []exchange
	sales := func() (found []exchange) {
		var said talk
		if problem := get("/api/messages", &said); problem != "" {
			t.Fatal(problem)
		}
		all = said.Exchanges
		for _, e := range all {
			if e.Question.Type == cardmsg.Sale && e.Answer != nil {
				found = append(found, e)
			}
		}
		return found
	}
	// The recorder can be a moment behind.
	if !until(5e9, func() bool { return len(sales()) == 4 }) {
		t.Fatalf("found %d answered sales, want 4: %v", len(sales()), all)
	}
	if !slices.IsSortedFunc(all, func(a, b exchange) int { return b.Question.At.Compare(a.Question.At) }) {
		t.Error("the newest isn't at the top")
	}
	first := sales()[3]
	for number, want := range map[int]string{4: dollars(b.run.amount), 22: cardmsg.ChipRead} {
		got := first.Question.field(number)
		if number == 4 {
			got = strings.TrimLeft(got, "0")
			want = strings.NewReplacer("$", "", ".", "", ",", "").Replace(want)
		}
		if got != want {
			t.Errorf("field %d is %q, want %q", number, got, want)
		}
	}
	if first.Answer.Type != cardmsg.SaleReply || first.Answer.field(38) != b.run.answers[1] || first.Answer.field(37) != first.Question.field(37) {
		t.Errorf("the wrong answer is with the question: %+v", first)
	}
	if !strings.HasPrefix(first.Question.Raw, cardmsg.Sale) {
		t.Errorf("the message as it travelled starts with %.10q", first.Question.Raw)
	}
	if !slices.ContainsFunc(all, func(e exchange) bool { return e.Question.Type == cardmsg.LineCheck }) {
		t.Error("no echo test, but the last step asks for one")
	}
	for _, path := range []string{"/api/logs", "/api/settings"} {
		if get(path, nil) == "" {
			t.Errorf("%s answers, but this lesson doesn't use it", path)
		}
	}
}

func TestLogsAreJoined(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("big-orders"); err != nil {
		t.Fatal(err)
	}
	get, _ := pageOf(t, b)
	var lines []logLine
	if problem := get("/api/logs", &lines); problem != "" {
		t.Fatal(problem)
	}
	wrote := map[string]int{}
	last := ""
	for _, l := range lines {
		wrote[l.Part]++
		var said struct{ Time string }
		if json.Unmarshal([]byte(l.Line), &said) == nil && said.Time != "" {
			if at := said.Time[:19]; last != "" && at > last {
				t.Fatalf("%s is under %s", at, last)
			} else {
				last = at
			}
		}
	}
	if len(wrote) != 3 {
		t.Errorf("lines from %v, want all three parts", wrote)
	}
}

func TestASettingIsSavedOrPutBack(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	get, post := pageOf(t, b)
	if post("/api/settings", url.Values{"part": {bankPart}}) == "" {
		t.Error("changed settings before anything was started")
	}
	if err := b.start("big-orders"); err != nil {
		t.Fatal(err)
	}
	limit := func() setting {
		t.Helper()
		var parts []partSettings
		if problem := get("/api/settings", &parts); problem != "" {
			t.Fatal(problem)
		}
		for _, p := range parts {
			for _, s := range p.Settings {
				if p.ID == bankPart && s.Name == "sale-limit" {
					return s
				}
			}
		}
		t.Fatal("the bank's limit isn't in Settings")
		return setting{}
	}
	if s := limit(); s.Value != "500.00" || !strings.Contains(s.Note, "5000.00") {
		t.Errorf("got %+v", s)
	}
	old, err := os.ReadFile(b.run.confFile(bankPart))
	if err != nil {
		t.Fatal(err)
	}
	for name, form := range map[string]url.Values{
		"another part":          {"part": {switchPart}, "name": {"addr"}, "value": {"1"}},
		"a path":                {"part": {"../certs/bank"}, "name": {"addr"}, "value": {"1"}},
		"a setting it lacks":    {"part": {bankPart}, "name": {"speed"}, "value": {"x"}},
		"two lines":             {"part": {bankPart}, "name": {"sale-limit"}, "value": {"1\nsettings = x"}},
		"nothing":               {"part": {bankPart}, "name": {"sale-limit"}, "value": {" "}},
		"a very long value":     {"part": {bankPart}, "name": {"sale-limit"}, "value": {strings.Repeat("1", maxSetting+1)}},
		"a name with no value":  {"part": {bankPart}, "name": {"sale-limit"}},
		"a value that stops it": {"part": {bankPart}, "name": {"sale-limit"}, "value": {"a lot"}},
	} {
		if post("/api/settings", form) == "" {
			t.Errorf("%s was accepted", name)
		}
		if now, err := os.ReadFile(b.run.confFile(bankPart)); err != nil || !bytes.Equal(now, old) {
			t.Fatalf("%s changed the file to %s (%v)", name, now, err)
		}
		if !b.lab.parts[bankPart].running() {
			t.Fatalf("%s left the bank stopped", name)
		}
	}
	if problem := post("/api/settings", url.Values{"part": {bankPart}, "name": {"sale-limit"}, "value": {" 5000.00 "}}); problem != "" {
		t.Fatal(problem)
	}
	if got := b.lab.parts[bankPart].loaded["sale-limit"]; got != "5000.00" {
		t.Errorf("the bank runs with %q", got)
	}
	findings, err := b.check(b.run.answers)
	if err != nil || !b.solved {
		t.Errorf("not solved with the page's own tools: %v, %v", findings, err)
	}
}

func TestOneAnswerAtATime(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("big-orders"); err != nil {
		t.Fatal(err)
	}
	right, err := b.answer("0", " 61 ")
	if err != nil || !right.OK || right.Yes == "" {
		t.Errorf("61 gives %+v, %v, want a yes and the reason", right, err)
	}
	if wrong, err := b.answer("0", "51"); err != nil || wrong.OK || wrong.Yes != "" {
		t.Errorf("51 gives %+v, %v, want a no that gives nothing away", wrong, err)
	}
	for _, task := range []string{"-1", "9", "x", ""} {
		if _, err := b.answer(task, "61"); err == nil {
			t.Errorf("there is a task %q", task)
		}
	}
	// Here the number of right answers is the score, so nobody may try them one by one.
	if err := b.start("six-declines"); err != nil {
		t.Fatal(err)
	}
	if got, err := b.answer("0", b.run.answers[0]); err == nil {
		t.Errorf("a case with a score says %+v", got)
	}
}

// Each of these cases asks how far a call got, so that has to be on the page.
func TestConnectionsShowHowFarACallGot(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]struct {
		port   func(Ports) int
		result string
	}{
		"all-cards-offline":      {func(p Ports) int { return p.Stranger }, turnedOff},
		"nothing-changed":        {func(p Ports) int { return p.Company }, brokenOff},
		"bank-running-no-answer": {func(p Ports) int { return p.Bank }, quiet},
		"who-said-no":            {func(p Ports) int { return p.Harbour }, hungUp},
		"what-a-thief-wants":     {func(p Ports) int { return p.Bank }, connected},
	} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			b := newBoard(t)
			if err := b.start(id); err != nil {
				t.Fatal(err)
			}
			if why := b.lab.notRecording(); why != "" {
				t.Skip(why)
			}
			if err := b.look(toolConnections, func(r *run) error { r.sell("approve", 6000); return nil }); err != nil {
				t.Fatal(err)
			}
			get, _ := pageOf(t, b)
			var list []connection
			if !until(15*time.Second, func() bool {
				list = nil
				if problem := get("/api/connections", &list); problem != "" {
					t.Fatal(problem)
				}
				return slices.ContainsFunc(list, func(c connection) bool {
					return strings.HasSuffix(c.To, ":"+strconv.Itoa(want.port(b.lab.ports))) && c.Result == want.result
				})
			}) {
				t.Errorf("no call to port %d that ended with %q in %+v", want.port(b.lab.ports), want.result, list)
			}
		})
	}
}

func TestAnEncryptedLineCanBeSwitchedOnAndOff(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("cards-in-plain-sight"); err != nil {
		t.Fatal(err)
	}
	get, post := pageOf(t, b)
	find := func(part, name string) setting {
		t.Helper()
		var parts []partSettings
		if problem := get("/api/settings", &parts); problem != "" {
			t.Fatal(problem)
		}
		for _, p := range parts {
			for _, s := range p.Settings {
				if p.ID == part && s.Name == name {
					return s
				}
			}
		}
		t.Fatalf("%s has no %s in Settings", part, name)
		return setting{}
	}
	cert, key, ca := find(bankPart, "cert"), find(bankPart, "key"), find(companyPart, "bank-ca")
	for _, s := range []setting{cert, key, ca} {
		if !s.Optional || !s.Off || s.Value == "" {
			t.Fatalf("got %+v, want one that can be switched on, with its value ready", s)
		}
	}
	change := func(cert, key, ca string) {
		t.Helper()
		for _, form := range []url.Values{
			{"part": {bankPart}, "name": {"cert", "key"}, "value": {cert, key}}, {"part": {companyPart}, "name": {"bank-ca"}, "value": {ca}},
		} {
			if problem := post("/api/settings", form); problem != "" {
				t.Fatal(problem)
			}
		}
	}
	change(cert.Value, key.Value, ca.Value)
	if find(bankPart, "cert").Off || find(companyPart, "bank-ca").Off {
		t.Error("still off")
	}
	change("", "", "")
	if s := find(bankPart, "cert"); !s.Off || s.Value != cert.Value {
		t.Errorf("switched off again: %+v", s)
	}
}

func TestSettingsSayWhatIsInAFile(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("nothing-changed"); err != nil {
		t.Fatal(err)
	}
	parts, err := b.settings()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range parts {
		for _, s := range p.Settings {
			if p.ID != companyPart || s.Name != "cert" {
				continue
			}
			if len(s.Choices) != 3 {
				t.Fatalf("got %+v, want the three certificates", s.Choices)
			}
			for _, c := range s.Choices {
				for _, want := range []string{"Belongs to:", "Made for:", "Signed by:", "Runs out:"} {
					if !strings.Contains(c.About, want) {
						t.Errorf("%s: %q doesn't say %q", c.File, c.About, want)
					}
				}
			}
			return
		}
	}
	t.Error("the certificate isn't in Settings")
}

func TestTheRoutesAreAList(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("turned-away"); err != nil {
		t.Fatal(err)
	}
	file := b.run.path("settings", "routes.csv")
	old, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.save(switchPart, []string{"routes"}, []string{"5,no-such-bank"}); err == nil {
		t.Error("the switch started with a bank that doesn't exist")
	}
	if now, err := os.ReadFile(file); err != nil || !bytes.Equal(now, old) {
		t.Errorf("the old list isn't back: %s, %v", now, err)
	}
	if err := b.save(switchPart, []string{"routes"}, []string{"4,our-bank\r\n5,harbour-bank"}); err != nil {
		t.Fatal(err)
	}
	if findings, err := b.check(b.run.answers); err != nil || !b.solved {
		t.Errorf("not solved: %v, %v", findings, err)
	}
}

func TestAFileIsPutBack(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	if err := b.start("only-online-customers"); err != nil {
		t.Fatal(err)
	}
	get, post := pageOf(t, b)
	differs := func() (names []string) {
		t.Helper()
		var files []copied
		if problem := get("/api/files", &files); problem != "" {
			t.Fatal(problem)
		}
		for _, f := range files {
			if f.Used != f.Approved {
				names = append(names, f.Name)
				if !slices.ContainsFunc(f.Lines, func(l line) bool { return l.Added }) {
					t.Errorf("%s: no line is marked", f.Name)
				}
			}
		}
		return names
	}
	changed := differs()
	if len(changed) != 1 {
		t.Fatalf("%v differ from their approved copies, want one", changed)
	}
	for _, name := range []string{"", "nothing.js", "../settings/bank.conf"} {
		if post("/api/files", url.Values{"name": {name}}) == "" {
			t.Errorf("%q was put back", name)
		}
	}
	if problem := post("/api/files", url.Values{"name": changed}); problem != "" {
		t.Fatal(problem)
	}
	if left := differs(); len(left) != 0 {
		t.Errorf("%v still differ", left)
	}
}
