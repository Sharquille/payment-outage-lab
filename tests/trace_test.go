package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTraceShowsOneSaleAsATable(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq isn't installed")
	}
	// The times are the awkward ones: no fraction, a short one, and another zone.
	for _, c := range []struct{ name, bank, checkout, want string }{
		{
			"UTC", "2026-12-26T05:11:18Z", "2026-12-26T05:11:18.07Z",
			`Sale TESTSALE0001, terminal STORE001. Times are UTC.

TIME          PART      WHAT HAPPENED
05:11:18.000  bank      sale answered
                        code: none   amount: $12.05   balance: $1000.00
05:11:18.070  checkout  WARNING: reversal not confirmed
                        error: no line   waiting: $0.50
`,
		},
		{
			"local time", "2026-12-26T01:11:18-04:00", "2026-12-26T01:11:18.0712345-04:00",
			`Sale TESTSALE0001, terminal STORE001. Times are UTC-04:00.

TIME          PART      WHAT HAPPENED
01:11:18.000  bank      sale answered
                        code: none   amount: $12.05   balance: $1000.00
01:11:18.071  checkout  WARNING: reversal not confirmed
                        error: no line   waiting: $0.50
`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, line := range map[string]string{
				"bank.log":     `{"time":"` + c.bank + `","level":"INFO","msg":"sale answered","part":"bank","sale":"TESTSALE0001","terminal":"STORE001","code":"","cents":1205,"balance":100000}`,
				"checkout.log": `{"time":"` + c.checkout + `","level":"WARN","msg":"reversal not confirmed","part":"checkout","sale":"TESTSALE0001","terminal":"STORE001","error":"no line","waiting_cents":50}`,
			} {
				other := strings.ReplaceAll(line, "TESTSALE0001", "OTHERSALE001")
				if err := os.WriteFile(filepath.Join(dir, name), []byte(other+"\n"+line+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := exec.Command("../scripts/trace.sh", "TESTSALE0001", dir+"/checkout.log", dir+"/bank.log").CombinedOutput()
			if err != nil || string(got) != c.want {
				t.Errorf("error %v, got:\n%s\nwant:\n%s", err, got, c.want)
			}
		})
	}
}
