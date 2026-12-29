//go:build wrkq_local

package wrkqapi

import (
	"context"
	"strings"
	"testing"
)

func TestReportRequiredFieldAndFanOut(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	codySeat := "cody@proj:" + f.loneTaskID

	plain := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "ordinary ask", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: "clod@proj:primary",
	})
	if plain.Envelopes[0].ReportRequired {
		t.Fatal("ordinary say unexpectedly set reportRequired")
	}
	if _, ok := terminalFieldsJSON(t, plain.Envelopes[0])["reportRequired"]; ok {
		t.Fatal("ordinary envelope serialized reportRequired key; want omitted")
	}

	fanout := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "dispatch brief", To: []string{"cody", "mable"},
		ReportRequired: true, PrincipalRef: "agent:clod", ScopeRef: "clod@proj:primary",
	})
	if len(fanout.Envelopes) != 2 {
		t.Fatalf("fanout wrote %d envelopes, want 2", len(fanout.Envelopes))
	}
	for _, env := range fanout.Envelopes {
		if env.Obligation != "reply_required" || !env.ReportRequired {
			t.Fatalf("fanout envelope %s = obligation %s reportRequired=%v, want reply_required/true", env.ID, env.Obligation, env.ReportRequired)
		}
		if got := terminalFieldsJSON(t, env)["reportRequired"]; got != true {
			t.Fatalf("fanout envelope %s json reportRequired = %v, want true", env.ID, got)
		}
		shown, err := f.api.EnvelopeShow(ctx, EnvelopeShowParams{Envelope: env.ID, PrincipalRef: "agent:clod"})
		if err != nil {
			t.Fatalf("show %s: %v", env.ID, err)
		}
		if !shown.ReportRequired {
			t.Fatalf("show %s lost reportRequired", env.ID)
		}
	}

	// Stop-gate read (pendingView) still treats a presented marked brief as blocking.
	briefID := fanout.Envelopes[0].ID
	f.present(t, briefID)
	pv := f.pendingView(t, false, codySeat)
	var foundMarked bool
	for _, item := range pv.Items {
		if item.ID == briefID && item.ReportRequired {
			foundMarked = true
		}
	}
	if !foundMarked {
		t.Fatalf("pendingView missing reportRequired on %s: %+v", briefID, pv.Items)
	}
	if !ackedSet(pv.Blocking)[briefID] {
		t.Fatalf("pendingView blocking = %v, want %s", pv.Blocking, briefID)
	}
}

func TestReportRequiredAdmissionRefusals(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()

	for name, params := range map[string]RoomSayParams{
		"fyi":          {Ref: f.loneTaskID, Body: "x", To: []string{"cody"}, FYI: true, ReportRequired: true},
		"note":         {Ref: f.loneTaskID, Body: "x", To: []string{"cody"}, Note: true, ReportRequired: true},
		"no addressee": {Ref: f.loneTaskID, Body: "x", ReportRequired: true},
	} {
		t.Run(name, func(t *testing.T) {
			params.PrincipalRef = "agent:clod"
			params.ScopeRef = "clod@proj:primary"
			if _, err := f.api.RoomSay(ctx, params); err == nil {
				t.Fatalf("reportRequired on %s was accepted", name)
			} else {
				_ = assertDomainCode(t, CodeValidation, err)
			}
		})
	}
	var count int
	if err := f.s.DB().QueryRow("SELECT COUNT(*) FROM envelopes").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("refused reportRequired says wrote %d envelopes", count)
	}
}

func TestReportRequiredPlainSaySkipsMarkedEnvelopes(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	codySeat := "cody@proj:" + f.loneTaskID
	clodSeat := "clod@proj:primary"

	markedPresented := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "brief presented", To: []string{"cody"}, ReportRequired: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	markedPending := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "brief pending", To: []string{"cody"}, ReportRequired: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	ordinaryPresented := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "answer presented", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	ordinaryPending := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "answer pending", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	ordinaryDeferred := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "deferred ask", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID

	f.present(t, markedPresented)
	f.present(t, ordinaryPresented)
	if _, err := f.api.EnvelopeDefer(ctx, EnvelopeDeferParams{
		Envelope: ordinaryDeferred, Reason: "later", PrincipalRef: "agent:cody", ScopeRef: codySeat,
	}); err != nil {
		t.Fatalf("defer: %v", err)
	}

	question := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "mid-task question", To: []string{clodSeat},
		PrincipalRef: "agent:cody", ScopeRef: codySeat,
	})
	got := ackedSet(question.Acked)
	if len(question.Acked) != 2 || !got[ordinaryPresented] || !got[ordinaryPending] {
		t.Fatalf("plain say acked %v, want [%s %s]", question.Acked, ordinaryPresented, ordinaryPending)
	}
	f.assertEnvelopeStates(t, map[string]string{
		markedPresented:   "presented",
		markedPending:     "pending",
		ordinaryPresented: "acked",
		ordinaryPending:   "acked",
		ordinaryDeferred:  "deferred",
	})

	// FYI and note plain says also skip marked envelopes.
	for _, extra := range []RoomSayParams{
		{Ref: f.loneTaskID, Body: "status fyi", To: []string{clodSeat}, FYI: true, PrincipalRef: "agent:cody", ScopeRef: codySeat},
		{Ref: f.loneTaskID, Body: "status note", To: []string{clodSeat}, Note: true, PrincipalRef: "agent:cody", ScopeRef: codySeat},
	} {
		r := f.say(t, extra)
		if len(r.Acked) != 0 {
			t.Fatalf("plain fyi/note acked marked envelopes: %v", r.Acked)
		}
	}
	f.assertEnvelopeStates(t, map[string]string{
		markedPresented: "presented",
		markedPending:   "pending",
	})
}

func TestReportRequiredScopedDischargeClearsPresentedUnmarked(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	codySeat := "cody@proj:" + f.loneTaskID
	clodSeat := "clod@proj:primary"
	mableSeat := "mable@proj:primary"

	brief := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "brief 1", To: []string{"cody"}, ReportRequired: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	secondBrief := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "brief 2", To: []string{"cody"}, ReportRequired: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	answer1 := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "answer 1", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	answer2 := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "answer 2", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	lateCorrection := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "late correction", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	deferredAsk := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "deferred", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	otherSenderPresented := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "from mable", To: []string{"cody"},
		PrincipalRef: "agent:mable", ScopeRef: mableSeat,
	}).Envelopes[0].ID

	for _, id := range []string{brief, secondBrief, answer1, answer2, deferredAsk, otherSenderPresented} {
		f.present(t, id)
	}
	if _, err := f.api.EnvelopeDefer(ctx, EnvelopeDeferParams{
		Envelope: deferredAsk, Reason: "hold", PrincipalRef: "agent:cody", ScopeRef: codySeat,
	}); err != nil {
		t.Fatalf("defer: %v", err)
	}

	// Selective --discharges on an ordinary envelope does NOT sweep other presented mail.
	selectiveOnly := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "only answer 1", To: []string{clodSeat},
		DischargeEnvelopeIDs: []string{answer1}, PrincipalRef: "agent:cody", ScopeRef: codySeat,
	})
	if len(selectiveOnly.Acked) != 1 || selectiveOnly.Acked[0] != answer1 {
		t.Fatalf("selective ordinary discharge acked %v, want [%s]", selectiveOnly.Acked, answer1)
	}
	f.assertEnvelopeStates(t, map[string]string{answer2: "presented", brief: "presented"})

	// Report naming the marked brief clears it AND every remaining unmarked presented
	// envelope from clodSeat to codySeat in this room, without touching pending, deferred,
	// another marked brief, or another sender's presented envelope.
	answer3 := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "answer 3", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	f.present(t, answer3)

	report := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "final report", To: []string{clodSeat, mableSeat},
		DischargeEnvelopeIDs: []string{brief}, PrincipalRef: "agent:cody", ScopeRef: codySeat,
	})
	got := ackedSet(report.Acked)
	if len(report.Acked) != 3 || !got[brief] || !got[answer2] || !got[answer3] {
		t.Fatalf("report acked %v, want [%s %s %s]", report.Acked, brief, answer2, answer3)
	}
	f.assertEnvelopeStates(t, map[string]string{
		brief:                "acked",
		answer2:              "acked",
		answer3:              "acked",
		lateCorrection:       "pending",
		deferredAsk:          "deferred",
		secondBrief:          "presented",
		otherSenderPresented: "presented",
	})

	// dischargedBy on every cleared envelope names the report envelope addressed to clodSeat.
	reportToClod := report.Envelopes[0].ID
	for _, id := range []string{brief, answer2, answer3} {
		shown, err := f.api.EnvelopeShow(ctx, EnvelopeShowParams{Envelope: id, PrincipalRef: "agent:cody"})
		if err != nil {
			t.Fatalf("show %s: %v", id, err)
		}
		if shown.DischargedBy == nil || *shown.DischargedBy != reportToClod {
			t.Fatalf("%s dischargedBy = %v, want %s", id, shown.DischargedBy, reportToClod)
		}
	}

	// Naming both a marked brief and an already-presented unmarked envelope in the same
	// --discharges call clears each once without duplicating ids in acked.
	answer4 := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "answer 4", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	f.present(t, answer4)
	report2 := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "second report", To: []string{clodSeat}, Note: true,
		DischargeEnvelopeIDs: []string{secondBrief, answer4}, PrincipalRef: "agent:cody", ScopeRef: codySeat,
	})
	got2 := ackedSet(report2.Acked)
	if len(report2.Acked) != 2 || !got2[secondBrief] || !got2[answer4] {
		t.Fatalf("report2 acked %v, want [%s %s]", report2.Acked, secondBrief, answer4)
	}
}

func TestReportRequiredAlreadyEndedDischargesStoredWithNotice(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	codySeat := "cody@proj:" + f.loneTaskID
	clodSeat := "clod@proj:primary"

	// 1. Named ended marked brief (failed after runtime restart) still stores the
	// report, returns one notice naming it, leaves the failed brief untouched, AND
	// sweeps unmarked presented mail from that sender while leaving pending/deferred open.
	failedBrief := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "brief before restart", To: []string{"cody"}, ReportRequired: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	f.present(t, failedBrief)
	failedEnv, err := f.api.EnvelopeFail(ctx, EnvelopeFailParams{
		Envelope: failedBrief, Reason: "runtime_terminated", Runtime: "rt-1", PrincipalRef: "agent:hrc",
	})
	if err != nil {
		t.Fatalf("fail brief: %v", err)
	}
	presentedAnswer := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "answer while working", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	pendingNote := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "unseen correction", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	f.present(t, presentedAnswer)

	afterRestart := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "report after restart", To: []string{clodSeat},
		DischargeEnvelopeIDs: []string{failedBrief}, PrincipalRef: "agent:cody", ScopeRef: codySeat,
	})
	if len(afterRestart.Envelopes) != 1 {
		t.Fatalf("expected stored report, got %d envelopes", len(afterRestart.Envelopes))
	}
	if len(afterRestart.Acked) != 1 || afterRestart.Acked[0] != presentedAnswer {
		t.Fatalf("acked = %v, want [%s]", afterRestart.Acked, presentedAnswer)
	}
	if len(afterRestart.Notices) != 1 || !strings.Contains(afterRestart.Notices[0], failedBrief) {
		t.Fatalf("notices = %q, want one notice naming %s", afterRestart.Notices, failedBrief)
	}
	reloadedFailed, err := f.api.EnvelopeShow(ctx, EnvelopeShowParams{Envelope: failedBrief, PrincipalRef: "agent:cody"})
	if err != nil {
		t.Fatal(err)
	}
	if reloadedFailed.State != "failed" || reloadedFailed.ETag != failedEnv.ETag {
		t.Fatalf("ended brief mutated: state=%s etag=%d (was %d)", reloadedFailed.State, reloadedFailed.ETag, failedEnv.ETag)
	}
	sweptShown, err := f.api.EnvelopeShow(ctx, EnvelopeShowParams{Envelope: presentedAnswer, PrincipalRef: "agent:cody"})
	if err != nil {
		t.Fatal(err)
	}
	if sweptShown.State != "acked" || sweptShown.DischargedBy == nil || *sweptShown.DischargedBy != afterRestart.Envelopes[0].ID {
		t.Fatalf("swept answer = state %s dischargedBy=%v, want acked by %s", sweptShown.State, sweptShown.DischargedBy, afterRestart.Envelopes[0].ID)
	}
	f.assertEnvelopeStates(t, map[string]string{pendingNote: "pending"})

	// 2. Named ended ordinary envelope (acked) stores the say, does NOT sweep unmarked
	// presented mail, and returns one notice naming it.
	stillPresented := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "another presented", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	f.present(t, stillPresented)

	repeatOrdinary := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "citing already acked ordinary", To: []string{clodSeat},
		DischargeEnvelopeIDs: []string{presentedAnswer}, PrincipalRef: "agent:cody", ScopeRef: codySeat,
	})
	if len(repeatOrdinary.Envelopes) != 1 || len(repeatOrdinary.Acked) != 0 {
		t.Fatalf("repeat ordinary = envelopes %d acked %v, want 1 / []", len(repeatOrdinary.Envelopes), repeatOrdinary.Acked)
	}
	if len(repeatOrdinary.Notices) != 1 || !strings.Contains(repeatOrdinary.Notices[0], presentedAnswer) {
		t.Fatalf("notices = %q, want one notice naming %s", repeatOrdinary.Notices, presentedAnswer)
	}
	f.assertEnvelopeStates(t, map[string]string{stillPresented: "presented"})

	// 3. Mix of open + withdrawn + expired named envelopes: open is cleared, ended
	// stay untouched, and ONE notice lists both ended envelopes.
	withdrawnAsk := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "withdrawn ask", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	if _, err := f.api.EnvelopeWithdraw(ctx, EnvelopeWithdrawParams{
		Envelope: withdrawnAsk, PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	expiredAsk := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "expired ask", To: []string{"cody"}, TTL: "1h",
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0].ID
	if _, err := f.s.DB().Exec("UPDATE envelopes SET expires_at = '2000-01-01T00:00:00Z' WHERE id = ?", expiredAsk); err != nil {
		t.Fatal(err)
	}
	f.observe(t)

	mixed := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "mixed discharge", To: []string{clodSeat},
		DischargeEnvelopeIDs: []string{stillPresented, withdrawnAsk, expiredAsk},
		PrincipalRef:         "agent:cody", ScopeRef: codySeat,
	})
	if len(mixed.Acked) != 1 || mixed.Acked[0] != stillPresented {
		t.Fatalf("mixed acked = %v, want [%s]", mixed.Acked, stillPresented)
	}
	if len(mixed.Notices) != 1 || !strings.Contains(mixed.Notices[0], withdrawnAsk) || !strings.Contains(mixed.Notices[0], expiredAsk) {
		t.Fatalf("mixed notices = %q, want one notice listing %s and %s", mixed.Notices, withdrawnAsk, expiredAsk)
	}
	f.assertEnvelopeStates(t, map[string]string{
		stillPresented: "acked",
		withdrawnAsk:   "withdrawn",
		expiredAsk:     "expired",
	})
}

func TestReportRequiredScopedDischargeRefusalsStay(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	codySeat := "cody@proj:" + f.loneTaskID
	clodSeat := "clod@proj:primary"
	mableSeat := "mable@proj:primary"

	valid := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "valid brief", To: []string{"cody"}, ReportRequired: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0]
	foreignRoom := f.say(t, RoomSayParams{
		Ref: f.memberTaskID, Body: "foreign", To: []string{"cody"},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0]
	wrongSender := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "from mable", To: []string{"cody"},
		PrincipalRef: "agent:mable", ScopeRef: mableSeat,
	}).Envelopes[0]
	wrongAddressee := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "to mable", To: []string{mableSeat},
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0]
	fyi := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "fyi", To: []string{"cody"}, FYI: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0]
	note := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "note", To: []string{"cody"}, Note: true,
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0]
	logEntry := f.say(t, RoomSayParams{
		Ref: f.loneTaskID, Body: "log",
		PrincipalRef: "agent:clod", ScopeRef: clodSeat,
	}).Envelopes[0]

	countEnvelopes := func() int {
		var n int
		if err := f.s.DB().QueryRow("SELECT COUNT(*) FROM envelopes").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := countEnvelopes()

	cases := []struct {
		name string
		ids  []string
		code string
	}{
		{"foreign room", []string{foreignRoom.ID}, CodeValidation},
		{"wrong sender", []string{wrongSender.ID}, CodeValidation},
		{"wrong addressee", []string{wrongAddressee.ID}, CodeValidation},
		{"fyi", []string{fyi.ID}, CodeValidation},
		{"note", []string{note.ID}, CodeValidation},
		{"log entry", []string{logEntry.ID}, CodeValidation},
		{"unknown id", []string{"EN-99999"}, CodeNotFound},
		{"empty id", []string{""}, CodeValidation},
		{"duplicate id", []string{valid.ID, valid.ID}, CodeValidation},
		{"duplicate id and uuid", []string{valid.ID, valid.UUID}, CodeValidation},
		{"empty list", []string{}, CodeValidation},
		{"valid mixed with foreign", []string{valid.ID, foreignRoom.ID}, CodeValidation},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.api.RoomSay(ctx, RoomSayParams{
				Ref: f.loneTaskID, Body: "refused", To: []string{clodSeat},
				DischargeEnvelopeIDs: tc.ids, PrincipalRef: "agent:cody", ScopeRef: codySeat,
			})
			_ = assertDomainCode(t, tc.code, err)
			if got := countEnvelopes(); got != before {
				t.Fatalf("%s wrote envelopes: %d -> %d", tc.name, before, got)
			}
			f.assertEnvelopeStates(t, map[string]string{valid.ID: "pending"})
		})
	}
}

func TestReportRequiredPairRoomNoticeExcludesMarked(t *testing.T) {
	hasStackNotice := func(notices []string) bool {
		for _, n := range notices {
			if strings.Contains(n, "one reply acks both") {
				return true
			}
		}
		return false
	}

	t.Run("marked standing then ordinary say emits no stack notice", func(t *testing.T) {
		f := newRoomFixture(t)
		senderSeat := "clod@proj:primary"
		targetSeat := "cody@proj:primary"
		opened := f.say(t, RoomSayParams{Ref: senderSeat, Body: "opener", PrincipalRef: "agent:cody", ScopeRef: targetSeat})
		roomID := *opened.Room.ID

		f.say(t, RoomSayParams{
			Ref: roomID, Body: "marked brief", To: []string{targetSeat}, ReportRequired: true,
			PrincipalRef: "agent:clod", ScopeRef: senderSeat,
		})
		second := f.say(t, RoomSayParams{
			Ref: roomID, Body: "follow-up", To: []string{targetSeat},
			PrincipalRef: "agent:clod", ScopeRef: senderSeat,
		})
		if hasStackNotice(second.Notices) {
			t.Fatalf("ordinary say after marked brief emitted 'one reply acks both': %q", second.Notices)
		}

		// A third ordinary say DOES stack with the second (unmarked) envelope, not the first (marked).
		third := f.say(t, RoomSayParams{
			Ref: roomID, Body: "another follow-up", To: []string{targetSeat},
			PrincipalRef: "agent:clod", ScopeRef: senderSeat,
		})
		want := targetSeat + " still owes you a reply here (" + second.Envelopes[0].ID + "); one reply acks both — put a second topic on its task"
		if len(third.Notices) != 1 || third.Notices[0] != want {
			t.Fatalf("third notices = %q, want [%q]", third.Notices, want)
		}
	})

	t.Run("ordinary standing then marked say emits no stack notice", func(t *testing.T) {
		f := newRoomFixture(t)
		senderSeat := "clod@proj:primary"
		targetSeat := "cody@proj:primary"
		opened := f.say(t, RoomSayParams{Ref: senderSeat, Body: "opener", PrincipalRef: "agent:cody", ScopeRef: targetSeat})
		roomID := *opened.Room.ID

		f.say(t, RoomSayParams{
			Ref: roomID, Body: "ordinary", To: []string{targetSeat},
			PrincipalRef: "agent:clod", ScopeRef: senderSeat,
		})
		marked := f.say(t, RoomSayParams{
			Ref: roomID, Body: "marked brief", To: []string{targetSeat}, ReportRequired: true,
			PrincipalRef: "agent:clod", ScopeRef: senderSeat,
		})
		if hasStackNotice(marked.Notices) {
			t.Fatalf("marked say after ordinary standing emitted 'one reply acks both': %q", marked.Notices)
		}
	})

	t.Run("marked standing then marked say emits no stack notice", func(t *testing.T) {
		f := newRoomFixture(t)
		senderSeat := "clod@proj:primary"
		targetSeat := "cody@proj:primary"
		opened := f.say(t, RoomSayParams{Ref: senderSeat, Body: "opener", PrincipalRef: "agent:cody", ScopeRef: targetSeat})
		roomID := *opened.Room.ID

		f.say(t, RoomSayParams{
			Ref: roomID, Body: "marked 1", To: []string{targetSeat}, ReportRequired: true,
			PrincipalRef: "agent:clod", ScopeRef: senderSeat,
		})
		marked2 := f.say(t, RoomSayParams{
			Ref: roomID, Body: "marked 2", To: []string{targetSeat}, ReportRequired: true,
			PrincipalRef: "agent:clod", ScopeRef: senderSeat,
		})
		if hasStackNotice(marked2.Notices) {
			t.Fatalf("marked say after marked standing emitted 'one reply acks both': %q", marked2.Notices)
		}
	})
}
