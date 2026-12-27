package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scripts/clean.sh deletes things, so this runs it in a copy of the folder, with
// a pretend Docker that only writes down what it is asked to delete.
func TestCleaningUpKeepsWhatIsNeeded(t *testing.T) {
	const pretendDocker = `
case "$*" in
*"docker.sh"*) ;; # the Docker lab doesn't exist
*rmi*) echo "$*" >> deleted ;;
*dangling*) echo "0ld0ld0ld0ld,0ld0ld0ld0ld,1.12GB" ;;
*unetlab*) [ ! -f locked ] || exit 2; echo payment-lab-bank:0.6.4 ;;
*images*) printf '%s\n' payment-lab-bank:0.6.4,b1,19MB payment-lab-desk:0.6.4,d1,1GB payment-lab-tap:0.5.0,t1,9MB my-own-project:1,m1,5MB ;;
*ps*) echo payment-lab-desk:0.6.4,c1 ;;
esac`
	for name, c := range map[string]struct {
		args, answer string
		locked       bool
		deleted      string // images, in order
		gone, stays  []string
	}{
		"no":           {answer: "no\n", stays: []string{"bin/a", "captures/a", "drill-progress.json"}},
		"no answer":    {stays: []string{"bin/a", "captures/a", "drill-progress.json"}},
		"nearly yes":   {answer: "yes please\n", stays: []string{"bin/a", "captures/a", "drill-progress.json"}},
		"yes":          {answer: "yes\n", deleted: "payment-lab-tap:0.5.0 0ld0ld0ld0ld", gone: []string{"bin"}, stays: []string{"captures/a", "drill-progress.json", "outside/a"}},
		"everything":   {args: "--everything", answer: "yes\n", deleted: "payment-lab-tap:0.5.0 0ld0ld0ld0ld", gone: []string{"bin", "captures", "drill-progress.json"}, stays: []string{"outside/a"}},
		"server":       {args: "eve-ng", answer: "yes\n", deleted: "payment-lab-tap:0.5.0 0ld0ld0ld0ld", stays: []string{"bin/a", "captures/a"}},
		"can't look":   {args: "eve-ng", answer: "yes\n", locked: true, stays: []string{"bin/a"}},
		"wrong option": {args: "--all", answer: "yes\n", stays: []string{"bin/a"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(file, text string) {
				file = filepath.Join(dir, file)
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range []string{"go.mod", "Dockerfile", "scripts/clean.sh"} {
				text, err := os.ReadFile(filepath.Join("..", file))
				if err != nil {
					t.Fatal(err)
				}
				write(file, string(text))
			}
			for _, file := range []string{"bin/a", "captures/a", "drill-progress.json", "outside/a"} {
				write(file, "x")
			}
			if err := os.Symlink(filepath.Join(dir, "outside"), filepath.Join(dir, "logs")); err != nil {
				t.Fatal(err)
			}
			if c.locked {
				write("locked", "")
			}
			write("pretend/docker", "#!/bin/sh"+pretendDocker)
			write("pretend/ssh", "#!/bin/sh"+pretendDocker)
			write("pretend/curl", "#!/bin/sh\n") // the lab isn't running
			// Here there may be no EVE-NG, so its lab files are pretend as well.
			write("pretend/sh", "#!/bin/sh\ncase \"$*\" in *unetlab*) exec docker unetlab ;; esac\nexec /bin/sh \"$@\"\n")

			cmd := exec.Command("/bin/sh", append([]string{"scripts/clean.sh"}, strings.Fields(c.args)...)...)
			cmd.Dir, cmd.Stdin = dir, strings.NewReader(c.answer)
			cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "pretend")+":"+os.Getenv("PATH"))
			out, _ := cmd.CombinedOutput()

			text, _ := os.ReadFile(filepath.Join(dir, "deleted"))
			var deleted []string
			for _, line := range strings.Split(strings.TrimSpace(string(text)), "\n") {
				deleted = append(deleted, line[strings.LastIndex(line, " ")+1:])
			}
			if got := strings.Join(deleted, " "); got != c.deleted {
				t.Errorf("deleted the images %q, want %q\n%s", got, c.deleted, out)
			}
			for _, file := range c.gone {
				if _, err := os.Lstat(filepath.Join(dir, file)); err == nil {
					t.Errorf("%s is still there\n%s", file, out)
				}
			}
			for _, file := range c.stays {
				if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
					t.Errorf("%s is gone\n%s", file, out)
				}
			}
		})
	}
}
