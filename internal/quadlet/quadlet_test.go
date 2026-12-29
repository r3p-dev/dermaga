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
				Networks:         inWeb,
				AppName:          "demo",
				ReleaseNumber:    1,
				Image:            "localhost/app-demo:r1",
				DropCapabilities: true,
			},
		},
		"custom-limits": {
			contSpec: ContainerSpec{
				Networks:      inWeb,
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
				Networks:         inWeb,
				AppName:          "worker",
				ReleaseNumber:    3,
				Image:            "localhost/worker:r3",
				ReadOnlyRoot:     true,
				DropCapabilities: true,
			},
		},
		"caps-added": {
			contSpec: ContainerSpec{
				Networks:         inWeb,
				AppName:          "proxy",
				ReleaseNumber:    1,
				Image:            "localhost/proxy:r1",
				DropCapabilities: true,
				AddCapabilities:  []string{"NET_BIND_SERVICE"},
			},
		},
		"env-file": {
			contSpec: ContainerSpec{
				Networks:         inWeb,
				AppName:          "backend",
				ReleaseNumber:    4,
				Image:            "localhost/backend:r4",
				EnvFile:          "/home/server/.config/dermaga/env/backend.env",
				DropCapabilities: true,
			},
		},
		"health-cmd": {
			contSpec: ContainerSpec{
				Networks:      inWeb,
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
				Networks:      inWeb,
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
		"project-network-unit": {
			isNetwork: true,
			netSpec:   NetworkSpec{NetworkName: "dg-net-shop", Strict: true},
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
				Networks:         []NetworkJoin{{Name: "dg-net-shop", Aliases: []string{"osrm", "router"}}},
				Command:          []string{"osrm-routed", "--algorithm", "ch", "/data/bandung-raya.osrm"},
				DropCapabilities: true,
				Volumes:          []VolumeMount{{VolumeName: "osrm-data", MountPath: "/data", ReadOnly: true}},
			},
		},
		"command-escaping": {
			contSpec: ContainerSpec{
				Networks:         inWeb,
				AppName:          "quoted",
				ReleaseNumber:    1,
				Image:            "localhost/quoted:r1",
				Command:          []string{"sh", "-c", `echo "a b" $HOME 100% \ 'x'`},
				DropCapabilities: true,
			},
		},
		"with-volumes": {
			contSpec: ContainerSpec{
				Networks:         inWeb,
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
			Networks:        inWeb,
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
	spec := ContainerSpec{AppName: "demo", ReleaseNumber: 1, Image: "localhost/app-demo:r1", Command: []string{"sh", ""}, Networks: inWeb}
	if _, err := RenderContainer(spec); err == nil {
		t.Error("a unit with an empty argument was rendered")
	}
}

// inWeb is a container without a name of its own on network web.
var inWeb = []NetworkJoin{{Name: "web"}}

// NET-1: a unit moves to other networks and changes nothing else, back to how dermaga before v0.18 wrote it too.
func TestSetNetworks_NET1(t *testing.T) {
	spec := ContainerSpec{AppName: "shop", ReleaseNumber: 1, Image: "localhost/app-shop:r1", Networks: []NetworkJoin{{Name: "web", Aliases: []string{"shop", "store"}}}}
	first, err := RenderContainer(spec)
	if err != nil {
		t.Fatal(err)
	}
	own := []NetworkJoin{{Name: "dg-net-a", Aliases: []string{"shop"}}, {Name: "web"}}
	spec.Networks = own
	want, _ := RenderContainer(spec)
	got := SetNetworks(string(first), own)
	if got != string(want) {
		t.Fatalf("moved unit:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(got, "\nNetwork=dg-net-a.network:alias=shop\nNetwork=web\n") {
		t.Fatalf("networks of:\n%s", got)
	}
	if again := SetNetworks(got, own); again != got {
		t.Fatalf("not the same the second time:\n%s", again)
	}
	old := SetOldNetwork(got, []string{"shop"})
	if !strings.Contains(old, "\nNetwork=web\nNetworkAlias=shop\n") || strings.Contains(old, "dg-net") {
		t.Fatalf("unit for v0.17:\n%s", old)
	}
}

// A container without a network would get Podman's default one, which every project shares.
func TestNoNetworkRefused_NET1(t *testing.T) {
	if _, err := RenderContainer(ContainerSpec{AppName: "demo", ReleaseNumber: 1, Image: "localhost/app-demo:r1"}); err == nil {
		t.Error("a unit without a network was rendered")
	}
}

// NET-3: a unit never carries an alias that another container answers to.
func TestAliasRefusedInUnits_NET3(t *testing.T) {
	for _, alias := range []string{"hook-relay", "traefik", "db-main", "app-x"} {
		spec := ContainerSpec{AppName: "demo", ReleaseNumber: 1, Image: "localhost/app-demo:r1", Networks: []NetworkJoin{{Name: "web", Aliases: []string{alias}}}}
		if _, err := RenderContainer(spec); err == nil {
			t.Errorf("container alias %q accepted", alias)
		}
		db := databaseSpec()
		db.Networks = []NetworkJoin{{Name: "web", Aliases: []string{alias}}}
		if _, err := RenderDatabase(db); err == nil {
			t.Errorf("database alias %q accepted", alias)
		}
	}
}
