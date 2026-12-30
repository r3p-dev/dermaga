package quadlet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dermaga/internal/name"
)

func databaseSpec() DatabaseSpec {
	return DatabaseSpec{
		Networks:  inWeb,
		Name:      "main",
		Image:     "docker.io/library/postgres:18@sha256:" + strings.Repeat("a", 64),
		MountPath: "/var/lib/postgresql",
		DBName:    "app",
		Username:  "dermaga",
		Limits:    Limits{Memory: "512m", CPUs: "1.0", PidsLimit: 256},
		Autostart: true,
	}
}

func TestDatabaseGolden_DB3_DB4(t *testing.T) {
	stopped := databaseSpec()
	stopped.Autostart = false
	stopped.EnvFile = "/home/server/.local/share/dermaga/env/databases/main.env"
	for file, spec := range map[string]DatabaseSpec{"database-running": databaseSpec(), "database-stopped-env": stopped} {
		got, err := RenderDatabase(spec)
		if err != nil {
			t.Fatal(err)
		}
		golden := filepath.Join("testdata", file+".golden")
		if *update {
			if err := os.WriteFile(golden, got, 0644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s:\n--- got\n%s\n--- want\n%s", file, got, want)
		}
		if !HasDatabaseMarker(string(got), spec.Name) || HasDatabaseMarker(string(got), "mai") || UnitImage(string(got)) != spec.Image {
			t.Errorf("%s: marker or image not found again", file)
		}
		if strings.Contains(string(got), "PublishPort") || strings.Contains(string(got), "POSTGRES_PASSWORD=") {
			t.Errorf("%s: publishes a port or carries a password", file)
		}
	}
}

func TestDatabaseInjectionRejected_SEC16(t *testing.T) {
	for _, bad := range []string{"", "x\nExecStartPre=/bin/evil", "x;id", "x$(id)", "x`id`", "x'y", `x"y`, "x y", "x|y", "x%y", "X"} {
		for field, set := range map[string]func(*DatabaseSpec){
			"Name":          func(s *DatabaseSpec) { s.Name = name.DatabaseUnit(bad) },
			"DBName":        func(s *DatabaseSpec) { s.DBName = bad },
			"Username":      func(s *DatabaseSpec) { s.Username = bad },
			"MountPath":     func(s *DatabaseSpec) { s.MountPath = bad },
			"Limits.Memory": func(s *DatabaseSpec) { s.Limits.Memory = "1g" + bad + " --privileged" },
			"Limits.CPUs":   func(s *DatabaseSpec) { s.Limits.CPUs = "1" + bad + " --privileged" },
		} {
			spec := databaseSpec()
			set(&spec)
			if _, err := RenderDatabase(spec); err == nil {
				t.Errorf("%s accepted %q", field, bad)
			}
		}
	}
	for _, bad := range []string{"a\nb", "/x\nSecret=y", "/x;y", "relative.env", "/x%h"} {
		spec := databaseSpec()
		spec.EnvFile = bad
		if _, err := RenderDatabase(spec); err == nil {
			t.Errorf("EnvFile accepted %q", bad)
		}
		spec = databaseSpec()
		spec.Image = "postgres:18" + bad
		if _, err := RenderDatabase(spec); err == nil && strings.ContainsAny(bad, "\n;") {
			t.Errorf("Image accepted %q", spec.Image)
		}
	}
	for _, bad := range []string{"pg_x", "template0", "template1", "1abc", strings.Repeat("a", 64)} {
		if ValidateDatabaseIdent(bad) == nil {
			t.Errorf("identifier %q accepted", bad)
		}
	}
}

// The longest database name still gives a valid volume unit (SEC-17, DB-3).
func TestDatabaseNameLimit_DB3(t *testing.T) {
	longest := strings.Repeat("a", name.MaxDatabaseNameLen)
	if err := name.ValidateDatabase(longest); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderVolume(VolumeSpec{VolumeName: name.DatabaseVolumeName(name.DatabaseUnit(longest))}); err != nil {
		t.Fatalf("volume of the longest name: %v", err)
	}
	if name.ValidateDatabase(longest+"a") == nil {
		t.Fatal("a name that gives a too long volume name was accepted")
	}
}
