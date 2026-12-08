package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureDirs_CreatesAllPathsWithPerms(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(base, "cache"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "run"))

	p := ResolvePaths()
	if err := EnsureDirs(p); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}

	secretDirs := []string{
		filepath.Dir(p.DBPath),
		filepath.Dir(p.KeyPath),
		p.SocketDir,
		p.MirrorsDir,
		p.BuildsDir,
		p.EnvDir,
	}
	for _, d := range secretDirs {
		info, err := os.Stat(d)
		if err != nil {
			t.Fatalf("Stat(%q): %v", d, err)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", d)
		}
		if perm := info.Mode().Perm(); perm != 0700 {
			t.Errorf("%q perm = %04o, want 0700", d, perm)
		}
	}

	otherDirs := []string{
		p.QuadletDir,
		p.UserUnitDir,
		p.TraefikDir,
		p.TraefikDynamicDir,
	}
	for _, d := range otherDirs {
		info, err := os.Stat(d)
		if err != nil {
			t.Fatalf("Stat(%q): %v", d, err)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", d)
		}
	}
}
