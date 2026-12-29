package quadlet

import (
	"context"
	"os"
	"strings"
	"testing"

	"dermaga/internal/host"
)

func TestDryRunValidatorWithFakeHost(t *testing.T) {
	fake := host.NewFakeHost()
	fake.CommandMock = func(name string, args ...string) ([]byte, error) {
		return []byte("---test.service---\n[Unit]\nDescription=test\n"), nil
	}

	validator := NewDryRunValidator(fake, "/mock/generator")
	ctx := context.Background()

	out, err := validator.ValidateUnit(ctx, "test.container", []byte("[Container]\nImage=alpine\n"), "/tmp/quadlet-test")
	if err != nil {
		t.Fatalf("validation failed: %v", err)
	}

	if !strings.Contains(string(out), "test.service") {
		t.Errorf("unexpected output: %s", string(out))
	}

	if len(fake.Commands) != 1 {
		t.Fatalf("expected 1 command call, got %d", len(fake.Commands))
	}

	cmd := fake.Commands[0]
	if cmd.Name != "/mock/generator" {
		t.Errorf("expected command /mock/generator, got %s", cmd.Name)
	}
	if len(cmd.Args) != 2 || cmd.Args[0] != "--dryrun" || cmd.Args[1] != "--user" {
		t.Errorf("unexpected args: %v", cmd.Args)
	}
	if len(cmd.Env) != 1 || cmd.Env[0] != "QUADLET_UNIT_DIRS=/tmp/quadlet-test" {
		t.Errorf("unexpected env: %v", cmd.Env)
	}
}

func TestDryRunValidatorWithDeps_RealGenerator(t *testing.T) {
	if _, err := os.Stat(DefaultGeneratorPath); err != nil {
		t.Skipf("podman-system-generator not present at %s: %v", DefaultGeneratorPath, err)
	}
	ctx := context.Background()
	realHost := host.NewRealHost()
	v := NewDryRunValidator(realHost, DefaultGeneratorPath)

	volBytes, err := RenderVolume(VolumeSpec{VolumeName: "uploads"})
	if err != nil {
		t.Fatalf("RenderVolume: %v", err)
	}
	contBytes, err := RenderContainer(ContainerSpec{
		Networks:         inWeb,
		AppName:          "demo",
		ReleaseNumber:    1,
		Image:            "docker.io/library/alpine:3.20@sha256:" + strings.Repeat("a", 64),
		DropCapabilities: true,
		Volumes:          []VolumeMount{{VolumeName: "uploads", MountPath: "/data"}},
	})
	if err != nil {
		t.Fatalf("RenderContainer: %v", err)
	}

	// Negative control: without the .volume unit in tempDir, the real generator rejects it.
	if _, err := v.ValidateUnit(ctx, "app-demo-r1.container", contBytes, t.TempDir()); err == nil {
		t.Fatal("expected real generator to fail without vol-uploads.volume in QUADLET_UNIT_DIRS")
	}

	// With ValidateUnitWithDeps, both units are present and pass.
	if _, err := v.ValidateUnitWithDeps(ctx, "app-demo-r1.container", contBytes, map[string][]byte{
		"vol-uploads.volume": volBytes,
	}, t.TempDir()); err != nil {
		t.Fatalf("ValidateUnitWithDeps with real generator failed: %v", err)
	}

	dbVol, err := RenderVolume(VolumeSpec{VolumeName: "db-main-data"})
	if err != nil {
		t.Fatal(err)
	}
	dbUnit, err := RenderDatabase(databaseSpec())
	if err != nil {
		t.Fatal(err)
	}
	out, err := v.ValidateUnitWithDeps(ctx, "db-main.container", dbUnit, map[string][]byte{"vol-db-main-data.volume": dbVol}, t.TempDir())
	if err != nil {
		t.Fatalf("database unit with the real generator: %v", err)
	}
	for _, want := range []string{"--secret dg-db-main-password,type=mount,target=postgres-password", "--user postgres", "--cap-drop all", "dg-vol-db-main-data:/var/lib/postgresql"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("generated service lacks %q:\n%s", want, out)
		}
	}
}
