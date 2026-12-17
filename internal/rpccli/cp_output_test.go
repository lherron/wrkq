//go:build wrkq_local

package rpccli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCopyPipedFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the production CLI")
	}
	bins := buildProductionBinaries(t)
	dir := seedFixture(t, bins, [][]string{
		{"mkdir", "inbox/box"}, {"touch", "inbox/one"}, {"touch", "inbox/two"}, {"touch", "inbox/box/one"},
	})
	for _, flag := range []string{"", "--json", "--ndjson", "--porcelain", "--1", "--0"} {
		args := []string{"cp", "inbox/one", "inbox/two", "inbox/box"}
		if flag != "" {
			args = append(args, flag)
		}
		got := runCLI(t, bins.wrkq, dir, args)
		if got.exit != 1 || !strings.Contains(got.stderr, "already exists") || strings.Contains(got.stdout, "dest_id") {
			t.Errorf("%v: %+v", args, got)
		}
		if flag == "--json" && (!json.Valid([]byte(got.stderr)) || got.stdout != "") {
			t.Errorf("expected single structured error: %+v", got)
		}
	}
	got := runCLI(t, bins.wrkq, dir, []string{"cp", "inbox/one", "inbox/two", "inbox/box", "--continue-on-error"})
	if got.exit != 5 || !strings.Contains(got.stderr, "already exists") || !strings.Contains(got.stdout, "dest_id") {
		t.Errorf("partial copy: %+v", got)
	}
	got = runCLI(t, bins.wrkq, dir, []string{"cp", "inbox/one", "inbox/two", "inbox/box", "--porcelain", "--continue-on-error"})
	if got.exit != 5 || strings.Count(got.stderr, "already exists") != 2 || got.stdout != "" {
		t.Errorf("both refused: %+v", got)
	}
}
