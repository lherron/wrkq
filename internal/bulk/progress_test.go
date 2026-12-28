package bulk

import (
	"bytes"
	"os"
	"testing"
	"time"
)

// A slow parallel operation must render progress at a bounded rate and stop
// its reporter when the workers finish.
func TestParallelProgressWaitsBetweenUpdates(t *testing.T) {
	capture, err := os.CreateTemp(t.TempDir(), "progress")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = capture.Close() }()
	origStderr := os.Stderr
	origIsTerminal := isTerminalFile
	os.Stderr = capture
	isTerminalFile = func(f *os.File) bool { return f == capture }
	defer func() {
		os.Stderr = origStderr
		isTerminalFile = origIsTerminal
	}()
	result := (&Operation{Jobs: 2, ShowProgress: true}).Execute([]string{"a", "b"}, func(string) error { time.Sleep(500 * time.Millisecond); return nil })
	if result.Succeeded != 2 {
		t.Fatalf("result: %+v", result)
	}
	data, err := os.ReadFile(capture.Name())
	if err != nil {
		t.Fatal(err)
	}
	updates := bytes.Count(data, []byte("Processing with"))
	if updates < 1 || updates > 10 {
		t.Fatalf("500ms operation rendered %d progress updates; want 1..10", updates)
	}
}

func TestProgressDoesNotWriteControlBytesWhenStdoutIsDevNull(t *testing.T) {
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()

	if isatty(devNull) {
		t.Fatalf("isatty(%s) = true, want false", os.DevNull)
	}

	capture, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = capture.Close() }()

	origStdout, origStderr := os.Stdout, os.Stderr
	os.Stdout = devNull
	os.Stderr = capture
	defer func() { os.Stdout, os.Stderr = origStdout, origStderr }()

	res := (&Operation{Jobs: 1, ShowProgress: true}).Execute([]string{"T-00001"}, func(string) error { return nil })
	if res.Succeeded != 1 {
		t.Fatalf("sequential result: %+v", res)
	}
	res = (&Operation{Jobs: 2, ShowProgress: true}).Execute([]string{"T-00001", "T-00002"}, func(string) error { return nil })
	if res.Succeeded != 2 {
		t.Fatalf("parallel result: %+v", res)
	}
	data, err := os.ReadFile(capture.Name())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.ContainsAny(data, "\r\x1b") {
		t.Fatalf("stderr received terminal control bytes when stdout is /dev/null and stderr is a file: %q", data)
	}

	// Verify the check inspects stderr (where progress is written), not stdout:
	// even if stdout reports as a terminal, redirected stderr gets no control bytes.
	origIsTerminal := isTerminalFile
	isTerminalFile = func(f *os.File) bool { return f == devNull }
	defer func() { isTerminalFile = origIsTerminal }()
	if err := capture.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := capture.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	res = (&Operation{Jobs: 1, ShowProgress: true}).Execute([]string{"T-00001"}, func(string) error { return nil })
	if res.Succeeded != 1 {
		t.Fatalf("sequential stderr-check result: %+v", res)
	}
	data, err = os.ReadFile(capture.Name())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.ContainsAny(data, "\r\x1b") {
		t.Fatalf("stderr received terminal control bytes when only stdout was a terminal: %q", data)
	}
}
