package drills

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

// caseFile writes down what the learner solved, in their own words.
func (b *Board) caseFile(w http.ResponseWriter, _ *http.Request) {
	b.view.Lock()
	past := maps.Clone(b.past)
	b.view.Unlock()

	var skills, table, cases strings.Builder
	solved := 0
	for _, d := range all {
		done, ok := past[d.id]
		if !ok {
			continue
		}
		solved++
		g := goals[d.id]
		fmt.Fprintf(&skills, "- %s\n", g.Can)
		alarm := "none"
		if done.Alarm != "" {
			alarm = "caught everything"
		} else if g.Alarm != nil {
			alarm = "not done"
		}
		fmt.Fprintf(&table, "| %s | %s | %s | %d min | %d | %s |\n",
			d.title, d.track, done.Solved.Format("2 January 2006"), max(1, done.Minutes), done.Hints, alarm)
		if d.lesson {
			if done.Update != "" {
				fmt.Fprintf(&cases, "\n## %s\n\n**In my own words:**\n\n%s\n", d.title, quote(done.Update))
			}
			continue
		}
		fmt.Fprintf(&cases, "\n## %s\n\n", d.title)
		if done.Complaint != "" {
			fmt.Fprintf(&cases, "**Complaint:** %s\n\n", done.Complaint)
		}
		if done.Urgency != "" {
			fmt.Fprintf(&cases, "**How urgent I called it:** %s. The lab's own answer: %s.\n\n", done.Urgency, g.Urgent)
		}
		fmt.Fprintf(&cases, "**What it was:** %s\n\n", d.learned.Cause)
		shown := done.Complaint
		for _, note := range []struct{ title, text, on string }{
			{"The update I wrote", done.Update, done.UpdateOn}, {"My change record", done.Change, done.ChangeOn},
		} {
			if note.text == "" {
				continue
			}
			if on := cmp.Or(note.on, done.Complaint); on != shown {
				fmt.Fprintf(&cases, "**The complaint that this is about:** %s\n\n", on)
				shown = on
			}
			fmt.Fprintf(&cases, "**%s:**\n\n%s\n\n", note.title, quote(note.text))
		}
		if done.Alarm != "" {
			fmt.Fprintf(&cases, "**The alarm I wrote:**\n\n    %s\n\n", done.Alarm)
		}
		if refs := g.references(); len(refs) > 0 {
			cases.WriteString("**On the official lists:**\n\n")
			for _, ref := range refs {
				if ref.Link != "" {
					fmt.Fprintf(&cases, "- [%s](%s)\n", ref.Name, ref.Link)
				} else {
					fmt.Fprintf(&cases, "- %s\n", ref.Name)
				}
			}
		}
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="payment-drills-case-file.md"`)
	fmt.Fprintf(w, "# Payment drills: case file\n\nMade on %s with the Payment outage lab. Solved: %d of %d.\n\n",
		time.Now().Format("2 January 2006"), solved, len(all))
	fmt.Fprint(w, "This is a practice record, not a certificate. The lab checked each repair, but nobody checked who did the work. It gives away the answers to these drills.\n")
	if solved == 0 {
		fmt.Fprint(w, "\nNothing is solved yet.\n")
		return
	}
	fmt.Fprintf(w, "\n## I can\n\n%s\n## Summary\n\n| Name | Track | Solved | Time | Hints | Alarm |\n|---|---|---|---|---|---|\n%s%s", skills.String(), table.String(), cases.String())
}

func quote(text string) string {
	lines := slices.Collect(strings.Lines(strings.TrimSpace(text)))
	for i := range lines {
		lines[i] = "> " + strings.TrimRight(lines[i], "\r\n")
	}
	return strings.Join(lines, "\n")
}
