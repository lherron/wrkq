package rpccli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestEnvelopeFailureDetailSurvivesWireAndHumanLabel(t *testing.T) {
	var envelope envelopeWire
	if err := json.Unmarshal([]byte(`{"state":"failed","failureReason":"unconfirmed","failureDetail":"its runtime ended first","dischargedBy":"EN-00009"}`), &envelope); err != nil {
		t.Fatal(err)
	}
	if got := envelopeStateLabel(envelope); !strings.Contains(got, "its runtime ended first") {
		t.Fatalf("failure line = %q", got)
	}
	b, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["failureDetail"] != "its runtime ended first" || fields["dischargedBy"] != "EN-00009" {
		t.Fatalf("wire lost terminal fields: %s", b)
	}
}

func TestWrkcInboxSentFailedCarriesFailureDetail(t *testing.T) {
	reason := "unconfirmed"
	detail := "the broker settled it submission.lost"
	view := envelopeInboxViewWire{
		PrincipalRef: "agent:neon",
		SentFailed: []envelopeWire{
			{
				ID:            "EN-00021",
				RoomKey:       "T-00001",
				Obligation:    "reply_required",
				State:         "failed",
				FailureReason: &reason,
				FailureDetail: &detail,
				CreatedAt:     "2026-12-28T20:00:00Z",
			},
			{
				ID:            "EN-00022",
				RoomKey:       "T-00001",
				Obligation:    "reply_required",
				State:         "failed",
				FailureReason: &reason,
				CreatedAt:     "2026-12-28T20:01:00Z",
			},
		},
	}

	raw, err := json.Marshal(wrkcInboxJSON(view))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		SentFailed []map[string]any `json:"sentFailed"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.SentFailed) != 2 {
		t.Fatalf("sentFailed len = %d, want 2", len(decoded.SentFailed))
	}
	if got := decoded.SentFailed[0]["failureDetail"]; got != detail {
		t.Fatalf("json sentFailed[0].failureDetail = %v, want %q (json=%s)", got, detail, raw)
	}
	if _, exists := decoded.SentFailed[1]["failureDetail"]; exists {
		t.Fatalf("json sentFailed[1] unexpectedly included empty failureDetail: %s", raw)
	}

	var ndjson bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&ndjson)
	if err := renderWrkcInboxNDJSON(cmd, nil, view, true); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(ndjson.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("ndjson lines = %d, want 2: %q", len(lines), ndjson.String())
	}
	var row0 map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &row0); err != nil {
		t.Fatal(err)
	}
	if got := row0["failureDetail"]; got != detail {
		t.Fatalf("ndjson sentFailed[0].failureDetail = %v, want %q (line=%s)", got, detail, lines[0])
	}
}

func TestWrkcShowDisplaysReportRequired(t *testing.T) {
	var marked envelopeWire
	if err := json.Unmarshal([]byte(`{"id":"EN-00031","roomKey":"T-18087","roomKind":"task","from":{"principalRef":"agent:mable","scopeRef":"mable@wrkq:primary"},"replyTo":"mable@wrkq:primary","to":{"principalRef":"agent:neon","scopeRef":"neon@wrkq:T-18087"},"obligation":"reply_required","reportRequired":true,"state":"presented","delivery":"queue","body":"brief","etag":2}`), &marked); err != nil {
		t.Fatal(err)
	}
	if !marked.ReportRequired {
		t.Fatal("envelopeWire lost reportRequired")
	}
	var markedOut bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&markedOut)
	if err := renderWrkcEnvelopeDetail(cmd, marked); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(markedOut.String(), "report_required: true") {
		t.Fatalf("wrkc show detail missing report_required: %q", markedOut.String())
	}

	unmarked := marked
	unmarked.ReportRequired = false
	var unmarkedOut bytes.Buffer
	cmd2 := &cobra.Command{}
	cmd2.SetOut(&unmarkedOut)
	if err := renderWrkcEnvelopeDetail(cmd2, unmarked); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(unmarkedOut.String(), "report_required") {
		t.Fatalf("wrkc show detail unexpectedly printed report_required for unmarked envelope: %q", unmarkedOut.String())
	}
	raw, err := json.Marshal(unmarked)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "reportRequired") {
		t.Fatalf("unmarked envelopeWire serialized reportRequired: %s", raw)
	}
}
