//go:build wrkq_local

package wrkqapi

import (
	"context"
	"strings"
	"testing"
)

// T-18185: mail to a pull recipient has no 24-hour horizon and says so at send.
func TestPullRecipientMailWaitsPastTheUndeliveredHorizon(t *testing.T) {
	f := newRoomFixture(t)
	WithPullRecipients([]string{"agent:dot"})(f.api)
	send := func(to string, fyi bool, ttl string) *WrkqRoomSayResult {
		return f.say(t, RoomSayParams{Ref: f.loneTaskID, Body: "hello", To: []string{to}, FYI: fyi, TTL: ttl, PrincipalRef: "agent:clod"})
	}
	const dot = "dot@agents:primary"
	want := map[string]string{}
	for _, fyi := range []bool{false, true} {
		sent := send(dot, fyi, "")
		if !sent.Envelopes[0].Pull || len(sent.Notices) == 0 || !strings.HasPrefix(sent.Notices[0], dot+" picks up its mail") || *sent.Notice != sent.Notices[0] {
			t.Fatalf("pull say (fyi=%v): pull=%v notices=%q", fyi, sent.Envelopes[0].Pull, sent.Notices)
		}
		want[sent.Envelopes[0].ID] = "pending"
		ordinary := send("cody", fyi, "")
		if ordinary.Envelopes[0].Pull || strings.Contains(strings.Join(ordinary.Notices, " "), "picks up its mail") {
			t.Fatalf("ordinary say (fyi=%v) reads as pull: %+v", fyi, ordinary.Notices)
		}
		want[ordinary.Envelopes[0].ID] = "failed"
	}
	openTTL := send(dot, false, "72h").Envelopes[0].ID
	pastTTL := send(dot, false, "72h").Envelopes[0].ID
	want[openTTL], want[pastTTL] = "pending", "expired"
	for id := range want {
		f.ageEnvelope(t, id, "-48 hours")
	}
	if _, err := f.s.DB().Exec(`UPDATE envelopes SET expires_at = strftime('%Y-%m-%dT%H:%M:%SZ','now','-1 hours') WHERE id = ?`, pastTTL); err != nil {
		t.Fatal(err)
	}
	f.observe(t)
	for id, state := range want {
		if got, _, _ := f.envelopeRow(t, id); got != state {
			t.Errorf("%s = %s, want %s", id, got, state)
		}
	}
	view, err := f.api.EnvelopePendingView(context.Background(), EnvelopePendingViewParams{Scopes: []string{dot}, IncludeFyi: true, PrincipalRef: "agent:clod"})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Items) != 3 {
		t.Fatalf("pendingView items = %d, want 3", len(view.Items))
	}
	for _, item := range view.Items {
		if !item.Pull {
			t.Errorf("pendingView %s lacks pull", item.ID)
		}
	}

	fanout := f.say(t, RoomSayParams{Ref: f.loneTaskID, Body: "both", To: []string{dot, "cody"}, PrincipalRef: "agent:clod"})
	if !strings.HasPrefix(fanout.Notices[0], dot+" picks up") {
		t.Errorf("fan-out notice = %q", fanout.Notices)
	}
	note := f.say(t, RoomSayParams{Ref: f.loneTaskID, Body: "note", To: []string{dot}, Note: true, PrincipalRef: "agent:clod"})
	if strings.Contains(strings.Join(note.Notices, " "), "picks up its mail") {
		t.Errorf("note carries the pull notice: %q", note.Notices)
	}
}
