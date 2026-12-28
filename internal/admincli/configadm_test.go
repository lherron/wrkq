package admincli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runConfigDoctorJSON(t *testing.T, dbPath string, extra ...string) configDoctorReport {
	t.Helper()
	args := append(extra, "config", "doctor", "--json", "--db", dbPath)
	out, err := runAdm(t, args...)
	if err != nil {
		t.Fatalf("wrkqadm %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	var report configDoctorReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("decode config doctor report: %v\n%s", err, out)
	}
	return report
}

func TestConfigDoctorActorResolution(t *testing.T) {
	_, dbPath := migratedDB(t, "config-doctor.db")
	attachDir := filepath.Join(t.TempDir(), "attachments")
	if err := os.MkdirAll(attachDir, 0o755); err != nil {
		t.Fatal(err)
	}

	clearPrincipalEnv := func(t *testing.T) {
		t.Helper()
		t.Setenv("WRKQ_ATTACH_DIR", attachDir)
		t.Setenv("WRKQ_PRINCIPAL_REF", "")
		t.Setenv("AGENT_SCOPE_REF", "")
		t.Setenv("ASP_SCOPE_REF", "")
		t.Setenv("ASP_HANDLE", "")
		t.Setenv("ASP_AGENT_ID", "")
		t.Setenv("ASP_PROJECT", "")
		t.Setenv("HRC_SESSION_REF", "")
	}

	t.Run("derives principal from runtime seat scope without warning", func(t *testing.T) {
		clearPrincipalEnv(t)
		t.Setenv("ASP_AGENT_ID", "clod")
		t.Setenv("AGENT_SCOPE_REF", "agent:clod:project:wrkq")
		t.Setenv("HRC_SESSION_REF", "agent:clod:project:wrkq/s1")

		report := runConfigDoctorJSON(t, dbPath)
		actor := report.Config["actor"]
		if !actor.Valid || actor.Value != "agent:clod" {
			t.Fatalf("actor = %+v, want valid agent:clod", actor)
		}
		if !strings.Contains(actor.Source, "AGENT_SCOPE_REF") {
			t.Errorf("actor.Source = %q, want runtime scope source naming AGENT_SCOPE_REF", actor.Source)
		}
		for _, w := range report.Warnings {
			if strings.Contains(w, "No principal configured") {
				t.Errorf("unexpected missing-principal warning: %v", report.Warnings)
			}
		}
	})

	t.Run("--as flag beats WRKQ_PRINCIPAL_REF env", func(t *testing.T) {
		clearPrincipalEnv(t)
		t.Setenv("WRKQ_PRINCIPAL_REF", "agent:clod")

		report := runConfigDoctorJSON(t, dbPath, "--as", "agent:cody")
		actor := report.Config["actor"]
		if !actor.Valid || actor.Value != "agent:cody" {
			t.Fatalf("actor = %+v, want valid agent:cody", actor)
		}
		if actor.Source != "command-line flag --as" {
			t.Errorf("actor.Source = %q, want command-line flag --as", actor.Source)
		}
	})

	t.Run("--principal-ref flag beats WRKQ_PRINCIPAL_REF env", func(t *testing.T) {
		clearPrincipalEnv(t)
		t.Setenv("WRKQ_PRINCIPAL_REF", "agent:clod")

		report := runConfigDoctorJSON(t, dbPath, "--principal-ref", "agent:cody")
		actor := report.Config["actor"]
		if !actor.Valid || actor.Value != "agent:cody" {
			t.Fatalf("actor = %+v, want valid agent:cody", actor)
		}
		if actor.Source != "command-line flag --principal-ref" {
			t.Errorf("actor.Source = %q, want command-line flag --principal-ref", actor.Source)
		}
	})

	t.Run("WRKQ_PRINCIPAL_REF env beats runtime seat scope", func(t *testing.T) {
		clearPrincipalEnv(t)
		t.Setenv("AGENT_SCOPE_REF", "agent:clod:project:wrkq")
		t.Setenv("WRKQ_PRINCIPAL_REF", "agent:cody")

		report := runConfigDoctorJSON(t, dbPath)
		actor := report.Config["actor"]
		if !actor.Valid || actor.Value != "agent:cody" {
			t.Fatalf("actor = %+v, want valid agent:cody", actor)
		}
		if actor.Source != "environment variable WRKQ_PRINCIPAL_REF" {
			t.Errorf("actor.Source = %q, want environment variable WRKQ_PRINCIPAL_REF", actor.Source)
		}
	})

	t.Run("warns when no principal source is set", func(t *testing.T) {
		clearPrincipalEnv(t)
		// Run in a clean temp dir so no project config file supplies default_principal_ref.
		origWD, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(origWD) })
		t.Setenv("HOME", t.TempDir())

		report := runConfigDoctorJSON(t, dbPath)
		actor := report.Config["actor"]
		if actor.Valid || actor.Value != "(not set)" {
			t.Fatalf("actor = %+v, want invalid (not set)", actor)
		}
		foundWarn := false
		for _, w := range report.Warnings {
			if strings.Contains(w, "No principal configured") {
				foundWarn = true
			}
		}
		if !foundWarn {
			t.Errorf("warnings = %v, want No principal configured", report.Warnings)
		}
	})
}
