package rpccli

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestLogEventSummaryOrderAndRuneTruncation(t *testing.T) {
	t.Run("stable field order prioritizes state, title, priority then alphabetical", func(t *testing.T) {
		payload := `{"zebra":"last","priority":2,"alpha":"first","title":"Short","state":"open","middle":"mid"}`
		e := logEvent{
			ID:        1,
			Timestamp: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
			EventType: "task.updated",
			Payload:   &payload,
		}
		want := "state=open, title=Short, priority=2, alpha=first, middle=..."
		for i := 0; i < 50; i++ {
			if got := formatLogEventSummary(e); got != want {
				t.Fatalf("iteration %d: formatLogEventSummary = %q, want %q", i, got, want)
			}
		}

		// Verify --oneline rendering is deterministic across repeated calls.
		var first bytes.Buffer
		if err := renderLogEventsOneline(&first, []logEvent{e}); err != nil {
			t.Fatalf("renderLogEventsOneline: %v", err)
		}
		if !strings.Contains(first.String(), want) {
			t.Fatalf("oneline output %q missing expected summary %q", first.String(), want)
		}
		for i := 0; i < 20; i++ {
			var next bytes.Buffer
			if err := renderLogEventsOneline(&next, []logEvent{e}); err != nil {
				t.Fatalf("renderLogEventsOneline: %v", err)
			}
			if next.String() != first.String() {
				t.Fatalf("oneline output drifted on run %d:\n got: %q\nwant: %q", i, next.String(), first.String())
			}
		}
	})

	t.Run("truncates on a rune boundary without splitting multi-byte UTF-8", func(t *testing.T) {
		// 50 ASCII chars after "title=" (6 chars) = 56 bytes, followed by 3-byte runes ("日").
		// Byte-slicing at [:57] splits the first "日" in half and produces invalid UTF-8.
		payload := `{"title":"` + strings.Repeat("a", 50) + `日本語日本語日本語"}`
		e := logEvent{Payload: &payload}
		got := formatLogEventSummary(e)
		if !utf8.ValidString(got) {
			t.Fatalf("formatLogEventSummary produced invalid UTF-8: %q", got)
		}
		if !strings.HasSuffix(got, "...") {
			t.Fatalf("formatLogEventSummary = %q, want trailing ellipsis", got)
		}
		if n := utf8.RuneCountInString(got); n != 60 {
			t.Fatalf("rune count = %d (%q), want 60", n, got)
		}
		want := "title=" + strings.Repeat("a", 50) + "日..."
		if got != want {
			t.Fatalf("formatLogEventSummary = %q, want %q", got, want)
		}
	})
}
