package rpccli

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/lherron/wrkq/internal/style"
	"github.com/spf13/cobra"
)

// logEvent mirrors the legacy internal/cli logEvent shape EXACTLY (field order +
// json tags + pointer/omitempty). The mirror decodes the server's compat history
// rows into this type so JSON/NDJSON re-encoding and the oneline/detailed/--patch
// renderers go through the SAME byte path as legacy. payload stays a raw STRING;
// --patch decodes it CLIENT-side (no extra RPC, no server-side patch projection).
type logEvent struct {
	ResourceID   *string   `json:"resource_id,omitempty"`
	TaskID       string    `json:"task_id,omitempty"`
	ID           int64     `json:"id"`
	Timestamp    time.Time `json:"timestamp"`
	PrincipalRef *string   `json:"principal_ref,omitempty"`
	ScopeRef     *string   `json:"scope_ref,omitempty"`
	ResourceType string    `json:"resource_type"`
	ResourceUUID string    `json:"resource_uuid"`
	EventType    string    `json:"event_type"`
	ETag         *int64    `json:"etag,omitempty"`
	Payload      *string   `json:"payload,omitempty"`
}

// newLogCmd mirrors `wrkq log <PATHSPEC|ID>` via wrkq.history.listView (the
// server-owned compatibility history read model over the generic event_log table —
// distinct from wrkf.event.query, which reads workflow_events). The server owns
// resource resolution (task/container/actor by friendly ID T-*/P-*/A- OR UUID),
// since/until filtering, and cursor.Apply + limit+1 + BuildNextCursor over
// event_log.id DESC. The CLI owns presentation (json/ndjson/oneline/detailed/patch).
//
// Implemented surface, two tiers:
//   - BYTE-PROVEN against legacy: --json, NDJSON (non-TTY default), --porcelain,
//     and the cursor / --since / --until / --limit / error / resource-resolution
//     modes (--porcelain next_cursor→stderr matches legacy).
//   - Implemented legacy renderer, documented NON-byte-stable (NOT byte-parity):
//     --oneline, the TTY detailed default, and --patch. Their Summary/Changes
//     lines iterate the decoded payload map, whose key order Go randomizes, so
//     legacy's OWN output is not byte-stable for multi-key payloads. Hard-gating
//     would make the mirror narrower than legacy without improving correctness;
//     instead these are exposed and guarded by an order-insensitive SEMANTIC test
//     (TestLogHumanModesSemanticParity), not byte equality.
func newLogCmd() *cobra.Command {
	var since, until, cursorTok string
	var oneline, patch, asJSON, porcelain bool
	var limit int
	cmd := &cobra.Command{
		Use:   "log <PATHSPEC|ID>",
		Short: "Show change history for a task, container, or promise",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tr, sc, closeFn, err := openMirror(cmd)
			if err != nil {
				return err
			}
			defer closeFn()

			// Legacy: applyProjectRootToSelector(args[0], defaultToRoot=false). The
			// scoper reproduces caller semantics; the server never reads project-root.
			target := sc.selector(args[0], false)

			params := map[string]any{"target": target}
			if since != "" {
				params["since"] = since
			}
			if until != "" {
				params["until"] = until
			}
			// Legacy always passes the flag value (default 50, 0 = unlimited). Send it
			// verbatim so the server applies the identical limit+1 / hasMore logic.
			params["limit"] = limit
			if cursorTok != "" {
				params["cursor"] = cursorTok
			}

			raw, err := tr.Call(cmd.Context(), "wrkq.history.listView", params)
			if err != nil {
				if re, ok := err.(*Error); ok {
					// Legacy surfaces resolve/query/cursor errors raw (the server
					// already includes the "failed to ...:" wrapping), without a
					// domain-code prefix.
					return rpcRefusal(re)
				}
				return err
			}
			var res struct {
				Items      []json.RawMessage `json:"items"`
				NextCursor string            `json:"next_cursor"`
			}
			if err := json.Unmarshal(raw, &res); err != nil {
				return err
			}

			// Legacy prints next_cursor to stderr (porcelain only) BEFORE rendering
			// rows to stdout; match that ordering.
			if porcelain && res.NextCursor != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "next_cursor=%s\n", res.NextCursor)
			}

			events, derr := decodeLogEvents(res.Items)
			if derr != nil {
				return derr
			}

			out := cmd.OutOrStdout()
			if asJSON {
				return renderLogEventsJSON(out, events)
			}
			if porcelain || (!isStdoutTTY(out) && !oneline && !patch) {
				return renderLogEventsNDJSON(out, events)
			}
			if oneline {
				return renderLogEventsOneline(out, events)
			}
			return renderLogEventsDetailed(out, events, patch)
		},
	}
	cmd.Flags().StringVar(&since, "since", "", "Show changes since date/time (YYYY-MM-DD or RFC3339)")
	cmd.Flags().StringVar(&until, "until", "", "Show changes until date/time (YYYY-MM-DD or RFC3339)")
	cmd.Flags().BoolVar(&oneline, "oneline", false, "Compact one-line format")
	cmd.Flags().BoolVar(&patch, "patch", false, "Show detailed payload changes")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&limit, "limit", 50, "Limit number of events (0 = unlimited)")
	cmd.Flags().StringVar(&cursorTok, "cursor", "", "Pagination cursor from previous page")
	cmd.Flags().BoolVar(&porcelain, "porcelain", false, "Machine-readable output with cursor on stderr")
	return cmd
}

// decodeLogEvents unmarshals the server projection rows into the legacy struct. A
// nil/empty item slice yields a nil slice so `--json` of an empty history encodes
// as `null` (legacy `var events []logEvent`), NOT `[]`.
func decodeLogEvents(items []json.RawMessage) ([]logEvent, error) {
	var events []logEvent
	for _, it := range items {
		var e logEvent
		if err := json.Unmarshal(it, &e); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, nil
}

func renderLogEventsJSON(w io.Writer, events []logEvent) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(events)
}

func renderLogEventsNDJSON(w io.Writer, events []logEvent) error {
	encoder := json.NewEncoder(w)
	for _, event := range events {
		if err := encoder.Encode(event); err != nil {
			return err
		}
	}
	return nil
}

func renderLogEventsOneline(w io.Writer, events []logEvent) error {
	for _, e := range events {
		actor := "system"
		if e.PrincipalRef != nil {
			actor = *e.PrincipalRef
		}
		timestamp := style.FormatLocalTime(e.Timestamp)
		fmt.Fprintf(w, "%s  %s  %s  by %s\n", timestamp, e.EventType, formatLogEventSummary(e), actor)
	}
	return nil
}

func renderLogEventsDetailed(w io.Writer, events []logEvent, showPatch bool) error {
	for i, e := range events {
		if i > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "\033[33mEvent %d\033[0m - %s\n", e.ID, e.EventType)
		fmt.Fprintf(w, "  Timestamp:  %s\n", style.FormatLocalTime(e.Timestamp))

		if e.PrincipalRef != nil {
			fmt.Fprintf(w, "  Principal:  %s\n", *e.PrincipalRef)
			if e.ScopeRef != nil {
				fmt.Fprintf(w, "  Scope:      %s\n", *e.ScopeRef)
			}
		} else {
			fmt.Fprintf(w, "  Actor:      system\n")
		}

		if e.ETag != nil {
			fmt.Fprintf(w, "  ETag:       %d\n", *e.ETag)
		}

		fmt.Fprintf(w, "  Summary:    %s\n", formatLogEventSummary(e))

		if showPatch && e.Payload != nil {
			fmt.Fprintln(w, "  Changes:")
			var payload map[string]interface{}
			if err := json.Unmarshal([]byte(*e.Payload), &payload); err == nil {
				for _, key := range sortedLogPayloadKeys(payload) {
					fmt.Fprintf(w, "    %s: %v\n", key, payload[key])
				}
			} else {
				fmt.Fprintf(w, "    %s\n", *e.Payload)
			}
		}
	}
	return nil
}

func sortedLogPayloadKeys(payload map[string]interface{}) []string {
	keys := make([]string, 0, len(payload))
	priorityKeys := []string{"state", "title", "priority"}
	seen := make(map[string]bool, len(priorityKeys))
	for _, key := range priorityKeys {
		if _, ok := payload[key]; ok {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	rest := make([]string, 0, len(payload)-len(keys))
	for key := range payload {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

func formatLogEventSummary(e logEvent) string {
	if e.Payload == nil {
		return "(no details)"
	}
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(*e.Payload), &payload); err != nil {
		return "(invalid payload)"
	}
	keys := sortedLogPayloadKeys(payload)
	if len(keys) == 0 {
		return "(no changes)"
	}
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", key, payload[key]))
	}
	summary := strings.Join(parts, ", ")
	runes := []rune(summary)
	if len(runes) > 60 {
		return string(runes[:57]) + "..."
	}
	return summary
}
