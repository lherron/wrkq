//go:build wrkq_local

package db

import (
	"path/filepath"
	"testing"
)

// T-18087: 000077 adds report_required to envelopes (default 0). Fresh
// databases and databases upgraded from 000076 with existing envelopes must
// both work, with pre-existing rows reading as unmarked (0).
func TestEnvelopeReportRequiredMigrationFreshAndUpgradeFrom000076(t *testing.T) {
	t.Run("fresh database", func(t *testing.T) {
		database, err := Open(filepath.Join(t.TempDir(), "fresh.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = database.Close() }()
		if err := database.Migrate(); err != nil {
			t.Fatalf("migrate fresh: %v", err)
		}
		if _, err := database.Exec(`INSERT INTO rooms (id, kind, opened_by_principal_ref, created_by_principal_ref, updated_by_principal_ref) VALUES ('R-77001','adhoc','agent:mable','agent:mable','agent:mable')`); err != nil {
			t.Fatal(err)
		}
		var room string
		if err := database.QueryRow("SELECT uuid FROM rooms WHERE id='R-77001'").Scan(&room); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`INSERT INTO envelopes (id, room_uuid, from_principal_ref, to_principal_ref, obligation, body, state, created_by_principal_ref, updated_by_principal_ref)
			VALUES ('EN-77001',?,'agent:mable','agent:neon','reply_required','default unmarked','pending','agent:mable','agent:mable')`, room); err != nil {
			t.Fatal(err)
		}
		var rr int
		if err := database.QueryRow("SELECT report_required FROM envelopes WHERE id='EN-77001'").Scan(&rr); err != nil {
			t.Fatal(err)
		}
		if rr != 0 {
			t.Fatalf("fresh default report_required = %d, want 0", rr)
		}
		if _, err := database.Exec(`INSERT INTO envelopes (id, room_uuid, from_principal_ref, to_principal_ref, obligation, report_required, body, state, created_by_principal_ref, updated_by_principal_ref)
			VALUES ('EN-77002',?,'agent:mable','agent:neon','reply_required',1,'marked','pending','agent:mable','agent:mable')`, room); err != nil {
			t.Fatal(err)
		}
		if err := database.QueryRow("SELECT report_required FROM envelopes WHERE id='EN-77002'").Scan(&rr); err != nil {
			t.Fatal(err)
		}
		if rr != 1 {
			t.Fatalf("marked report_required = %d, want 1", rr)
		}
		if _, err := database.Exec(`INSERT INTO envelopes (id, room_uuid, from_principal_ref, to_principal_ref, obligation, report_required, body, state, created_by_principal_ref, updated_by_principal_ref)
			VALUES ('EN-77003',?,'agent:mable','agent:neon','reply_required',2,'invalid','pending','agent:mable','agent:mable')`, room); err == nil {
			t.Fatal("invalid report_required=2 was admitted")
		}
	})

	t.Run("upgrade from 000076 preserves existing envelopes as unmarked", func(t *testing.T) {
		const target = "000077_envelope_report_required.sql"
		database, err := Open(filepath.Join(t.TempDir(), "upgrade.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = database.Close() }()
		if _, err := database.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')))`); err != nil {
			t.Fatal(err)
		}
		entries, err := migrationsFS.ReadDir("migrations")
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Name() >= target {
				continue
			}
			content, rerr := migrationsFS.ReadFile(filepath.Join("migrations", entry.Name()))
			if rerr != nil {
				t.Fatal(rerr)
			}
			if err := database.applyMigration(entry.Name(), content); err != nil {
				t.Fatalf("apply %s: %v", entry.Name(), err)
			}
		}

		if _, err := database.Exec(`INSERT INTO rooms (id, kind, opened_by_principal_ref, created_by_principal_ref, updated_by_principal_ref) VALUES ('R-77076','adhoc','agent:mable','agent:mable','agent:mable')`); err != nil {
			t.Fatal(err)
		}
		var room string
		if err := database.QueryRow("SELECT uuid FROM rooms WHERE id='R-77076'").Scan(&room); err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct {
			id, obligation, state string
		}{
			{"EN-77010", "reply_required", "pending"},
			{"EN-77011", "reply_required", "presented"},
			{"EN-77012", "reply_required", "acked"},
			{"EN-77013", "fyi", "pending"},
			{"EN-77014", "note", "acked"},
		} {
			if _, err := database.Exec(`INSERT INTO envelopes (id, room_uuid, from_principal_ref, to_scope_ref, to_principal_ref, obligation, body, state, created_by_principal_ref, updated_by_principal_ref)
				VALUES (?, ?, 'agent:mable', 'neon@wrkq:T-18087', 'agent:neon', ?, 'pre-000077', ?, 'agent:mable', 'agent:mable')`,
				row.id, room, row.obligation, row.state); err != nil {
				t.Fatalf("seed %s: %v", row.id, err)
			}
		}

		content, err := migrationsFS.ReadFile("migrations/" + target)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.applyMigration(target, content); err != nil {
			t.Fatalf("apply %s: %v", target, err)
		}

		for _, id := range []string{"EN-77010", "EN-77011", "EN-77012", "EN-77013", "EN-77014"} {
			var rr bool
			if err := database.QueryRow("SELECT report_required FROM envelopes WHERE id = ?", id).Scan(&rr); err != nil {
				t.Fatalf("read %s: %v", id, err)
			}
			if rr {
				t.Fatalf("pre-existing envelope %s read report_required=true, want false", id)
			}
		}

		var fk int
		if err := database.QueryRow("SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if fk != 0 {
			t.Fatalf("foreign key errors = %d", fk)
		}
	})
}
