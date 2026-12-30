package look

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestTheStylesheetFindsItsFiles(t *testing.T) {
	mux := http.NewServeMux()
	Add(mux)
	pages := httptest.NewServer(mux)
	defer pages.Close()
	css, err := fs.ReadFile(files, "files/look.css")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"look.css", "favicon.svg"} // what the pages ask for
	for _, found := range regexp.MustCompile(`url\(([^)]+)\)`).FindAllSubmatch(css, -1) {
		names = append(names, string(found[1]))
	}
	if len(names) != 5 {
		t.Errorf("the stylesheet uses %v, not two typefaces and the mark", names[2:])
	}
	for _, name := range names {
		reply, err := http.Get(pages.URL + "/look/" + name)
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		if reply.StatusCode != http.StatusOK {
			t.Errorf("%s: %s", name, reply.Status)
		}
	}
}
