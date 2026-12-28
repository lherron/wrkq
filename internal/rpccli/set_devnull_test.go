//go:build wrkq_local

package rpccli

import (
	"os"
	"testing"
)

func TestBulkSetWithDevNullStdoutWritesNothingToStderr(t *testing.T) {
	f := newContainerLifecycleFixture(t, "bulk-devnull", true)

	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()

	if isStdoutTTY(devNull) {
		t.Fatalf("isStdoutTTY(%s) = true, want false", os.DevNull)
	}

	stderrCapture, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stderrCapture.Close() }()

	origStderr := os.Stderr
	os.Stderr = stderrCapture
	defer func() { os.Stderr = origStderr }()

	cmd := NewRootCmdFor("wrkq")
	cmd.SetArgs([]string{"--db", f.dbPath, "--principal-ref", "agent:neon", "set", f.taskID, "--priority", "3"})
	cmd.SetOut(devNull)
	cmd.SetErr(stderrCapture)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("wrkq set failed: %v", err)
	}

	data, err := os.ReadFile(stderrCapture.Name())
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("stderr not empty when stdout is /dev/null: %q", data)
	}
}
