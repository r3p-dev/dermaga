package quadlet

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "update golden files")

func TestQuadletGolden(t *testing.T) {
	cases := map[string]struct {
		isNetwork bool
		isVolume  bool
		netSpec   NetworkSpec
		volSpec   VolumeSpec
		contSpec  ContainerSpec
	}{
		"minimal": {
			contSpec: ContainerSpec{
				AppName:          "demo",
				ReleaseNumber:    1,
				Image:            "localhost/app-demo:r1",
				DropCapabilities: true,
			},
		},
		"custom-limits": {
			contSpec: ContainerSpec{
				AppName:       "shop",
				ReleaseNumber: 2,
				Image:         "ghcr.io/org/shop:sha256-abcdef",
				Limits: Limits{
					Memory:    "1g",
					CPUs:      "2.0",
					PidsLimit: 256,
				},
				DropCapabilities: true,
			},
		},
		"readonly-root": {
			contSpec: ContainerSpec{
				AppName:          "worker",
				ReleaseNumber:    3,
				Image:            "localhost/worker:r3",
				ReadOnlyRoot:     true,
				DropCapabilities: true,
			},
		},
		"caps-added": {
			contSpec: ContainerSpec{
				AppName:          "proxy",
				ReleaseNumber:    1,
				Image:            "localhost/proxy:r1",
				DropCapabilities: true,
				AddCapabilities:  []string{"NET_BIND_SERVICE"},
			},
		},
		"env-file": {
			contSpec: ContainerSpec{
				AppName:          "backend",
				ReleaseNumber:    4,
				Image:            "localhost/backend:r4",
				EnvFile:          "/home/server/.config/dermaga/env/backend.env",
				DropCapabilities: true,
			},
		},
		"health-cmd": {
			contSpec: ContainerSpec{
				AppName:       "backend-api",
				ReleaseNumber: 5,
				Image:         "localhost/backend-api:r5",
				Health: HealthSpec{
					Type:          "cmd",
					Cmd:           "curl -fsS http://localhost:8080/health || exit 1",
					TimeoutSec:    45,
					NotifyHealthy: true,
				},
				DropCapabilities: true,
			},
		},
		"url-escaped-health": {
			contSpec: ContainerSpec{
				AppName:       "api-server",
				ReleaseNumber: 1,
				Image:         "docker.io/library/api:v1",
				Health: HealthSpec{
					Type:          "cmd",
					Cmd:           "curl -f http://localhost:8080/health%20check",
					TimeoutSec:    30,
					NotifyHealthy: true,
				},
				DropCapabilities: false,
			},
		},
		"network-unit": {
			isNetwork: true,
			netSpec: NetworkSpec{
				NetworkName: "web",
			},
		},
		"volume-unit": {
			isVolume: true,
			volSpec: VolumeSpec{
				VolumeName: "uploads",
			},
		},
		"internal-command-readonly": {
			contSpec: ContainerSpec{
				AppName:          "osrm",
				ReleaseNumber:    2,
				Image:            "ghcr.io/project-osrm/osrm-backend@sha256:e1929ae2818226284d7ef007329098a30851c11528ab3712bc9c8d68da78278b",
				NetworkAlias:     "osrm",
				Command:          []string{"osrm-routed", "--algorithm", "ch", "/data/bandung-raya.osrm"},
				DropCapabilities: true,
				Volumes:          []VolumeMount{{VolumeName: "osrm-data", MountPath: "/data", ReadOnly: true}},
			},
		},
		"command-escaping": {
			contSpec: ContainerSpec{
				AppName:          "quoted",
				ReleaseNumber:    1,
				Image:            "localhost/quoted:r1",
				Command:          []string{"sh", "-c", `echo "a b" $HOME 100% \ 'x'`},
				DropCapabilities: true,
			},
		},
		"with-volumes": {
			contSpec: ContainerSpec{
				AppName:          "umima",
				ReleaseNumber:    1,
				Image:            "docker.io/library/caddy:2.9.1-alpine@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
				DropCapabilities: true,
				Volumes: []VolumeMount{
					{VolumeName: "uploads", MountPath: "/app/uploads"},
					{VolumeName: "osrm-data", MountPath: "/data"},
				},
			},
		},
	}

	testdataDir := filepath.Join("testdata")
	if err := os.MkdirAll(testdataDir, 0755); err != nil {
		t.Fatalf("creating testdata dir: %v", err)
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var got []byte
			var err error

			if tc.isNetwork {
				got, err = RenderNetwork(tc.netSpec)
			} else if tc.isVolume {
				got, err = RenderVolume(tc.volSpec)
			} else {
				got, err = RenderContainer(tc.contSpec)
			}
			if err != nil {
				t.Fatalf("rendering failed: %v", err)
			}

			goldenFile := filepath.Join(testdataDir, name+".golden")
			if *update {
				if err := os.WriteFile(goldenFile, got, 0644); err != nil {
					t.Fatalf("writing golden file: %v", err)
				}
			}

			want, err := os.ReadFile(goldenFile)
			if err != nil {
				t.Fatalf("reading golden file %q: %v (run with -update to generate)", goldenFile, err)
			}

			if string(got) != string(want) {
				t.Errorf("mismatch in golden test %s:\n--- Got:\n%s\n--- Want:\n%s", name, string(got), string(want))
			}
		})
	}
}

func TestValidate_DangerousCapabilitiesRejected(t *testing.T) {
	for _, capName := range []string{"ALL", "SYS_ADMIN", "SYS_PTRACE"} {
		if err := ValidateAllowedCapabilities([]string{capName}); err == nil {
			t.Errorf("expected capability %q to be rejected on create/update", capName)
		}
		// Existing apps with older stored capabilities must still pass ValidateContainerSpec for reconcile/redeploy.
		if err := ValidateContainerSpec(ContainerSpec{
			AppName:         "demo",
			ReleaseNumber:   1,
			Image:           "localhost/app-demo:r1",
			AddCapabilities: []string{capName},
		}); err != nil {
			t.Errorf("expected existing capability %q to still reconcile/redeploy, got %v", capName, err)
		}
	}
	// Negative control: NET_BIND_SERVICE is allowed.
	if err := ValidateAllowedCapabilities([]string{"NET_BIND_SERVICE"}); err != nil {
		t.Errorf("expected NET_BIND_SERVICE to be allowed, got %v", err)
	}
}

func TestValidate_MountPathsAndVolumes(t *testing.T) {
	badPaths := []string{
		"",
		"relative/path",
		"/data/../etc",
		"/data/",
		"/",
		"/etc",
		"/proc/1",
		"/sys/fs",
		"/dev/shm",
		"/data\ninjection",
		"/data%h",
		"/data:ro",
	}
	for _, p := range badPaths {
		if err := ValidateMountPath(p); err == nil {
			t.Errorf("expected mount path %q to be rejected", p)
		}
	}
	for _, p := range []string{"/data", "/app/uploads", "/var/lib/postgresql/data"} {
		if err := ValidateMountPath(p); err != nil {
			t.Errorf("expected mount path %q to be valid, got %v", p, err)
		}
	}
	if err := ValidateVolumeSpec(VolumeSpec{VolumeName: "traefik"}); err == nil {
		t.Error("expected reserved volume name to be rejected")
	}
	if err := ValidateVolumeSpec(VolumeSpec{VolumeName: "Bad_Name"}); err == nil {
		t.Error("expected invalid volume name to be rejected")
	}
}

// APP-12: a start command splits like a shell line for quoting only; anything else is refused.
func TestSplitCommand_APP12(t *testing.T) {
	ok := map[string][]string{
		"":                                   nil,
		"   ":                                nil,
		"osrm-routed --algorithm ch /data/x": {"osrm-routed", "--algorithm", "ch", "/data/x"},
		`node -e 'console.log("hi")'`:        {"node", "-e", `console.log("hi")`},
		`echo "a \"b\" \\c \d" $HOME`:        {"echo", `a "b" \c \d`, "$HOME"},
		`a\ b`:                               {"a b"},
	}
	for line, want := range ok {
		got, err := SplitCommand(line)
		if err != nil || strings.Join(got, "\x00") != strings.Join(want, "\x00") || len(got) != len(want) {
			t.Errorf("SplitCommand(%q) = %q, %v; want %q", line, got, err, want)
		}
	}
	for _, bad := range []string{`echo "open`, `echo 'open`, `trailing\`, "a \"b\nc\"", strings.Repeat("x ", MaxCommandArgs+1), strings.Repeat("x", MaxCommandBytes+1)} {
		if got, err := SplitCommand(bad); err == nil {
			t.Errorf("SplitCommand(%.30q) = %q, want an error", bad, got)
		}
	}
}

// APP-12: Quadlet drops an empty argument from Exec= (dermaga-vm, Podman 5.4.2), so the command would run
// with its arguments shifted; an empty argument is refused instead.
func TestEmptyCommandArgumentRefused_APP12(t *testing.T) {
	for _, line := range []string{`a ''`, `a "" b`, `'' a`} {
		if got, err := SplitCommand(line); err == nil {
			t.Errorf("SplitCommand(%q) = %q, want an error", line, got)
		}
	}
	spec := ContainerSpec{AppName: "demo", ReleaseNumber: 1, Image: "localhost/app-demo:r1", Command: []string{"sh", ""}}
	if _, err := RenderContainer(spec); err == nil {
		t.Error("a unit with an empty argument was rendered")
	}
}

// NET-3: a unit never carries an alias that another container answers to.
func TestAliasRefusedInUnits_NET3(t *testing.T) {
	for _, alias := range []string{"hook-relay", "traefik", "db-main", "app-x"} {
		spec := ContainerSpec{AppName: "demo", ReleaseNumber: 1, Image: "localhost/app-demo:r1", NetworkAlias: alias}
		if _, err := RenderContainer(spec); err == nil {
			t.Errorf("container alias %q accepted", alias)
		}
		db := databaseSpec()
		db.NetworkAlias = alias
		if _, err := RenderDatabase(db); err == nil {
			t.Errorf("database alias %q accepted", alias)
		}
	}
}
