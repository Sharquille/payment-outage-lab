package safefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFolderStopsAtItsLimit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "captures")
	if err := Folder(dir); err != nil {
		t.Fatal("a new folder:", err)
	}
	for i, name := range []string{"one", "two"} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(maxFolder/2 + 1); err != nil { // takes no space
			t.Fatal(err)
		}
		f.Close()
		if err := Folder(dir); (err != nil) != (i == 1) {
			t.Errorf("with %d files: %v", i+1, err)
		}
	}
}
