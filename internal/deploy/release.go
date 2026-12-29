package deploy

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// RuntimeConfig is the non-secret part of a release's runtime configuration, stored as JSON on
// the deployment row (DEP-4). The environment lives in an encrypted env version (DEC-32).
type RuntimeConfig struct {
	Port                int     `json:"port"`
	Command             *string `json:"command,omitempty"`
	ReleaseCommand      *string `json:"release_command,omitempty"`
	HealthType          string  `json:"health_type"`
	HealthPath          *string `json:"health_path,omitempty"`
	HealthCmd           *string `json:"health_cmd,omitempty"`
	HealthTimeoutSec    int     `json:"health_timeout_sec"`
	HealthConsecutive   int     `json:"health_consecutive"`
	HealthIntervalSec   int     `json:"health_interval_sec,omitempty"`
	HealthTryTimeoutSec int     `json:"health_try_timeout_sec,omitempty"`
	MemoryLimit         string  `json:"memory_limit"`
	CPULimit            string  `json:"cpu_limit"`
	PidsLimit           int     `json:"pids_limit"`
	ReadOnlyRoot        bool    `json:"read_only_root"`
	AddCapabilities     string  `json:"add_capabilities"`

	// Only on the fresh copy that a rename starts: the names to put back when it fails (APP-17).
	RenamedFrom string `json:"renamed_from,omitempty"`
	RenamedTo   string `json:"renamed_to,omitempty"`
}

// RuntimeConfigOf captures the app's current settings for a new release.
func RuntimeConfigOf(app *store.App) RuntimeConfig {
	return RuntimeConfig{
		Port: app.Port, Command: app.Command, ReleaseCommand: app.ReleaseCommand,
		HealthType: app.HealthType, HealthPath: app.HealthPath, HealthCmd: app.HealthCmd,
		HealthTimeoutSec: app.HealthTimeoutSec, HealthConsecutive: app.HealthConsecutive,
		HealthIntervalSec: app.HealthIntervalSec, HealthTryTimeoutSec: app.HealthTryTimeoutSec,
		MemoryLimit: app.MemoryLimit, CPULimit: app.CPULimit, PidsLimit: app.PidsLimit,
		ReadOnlyRoot: app.ReadOnlyRoot, AddCapabilities: app.AddCapabilities,
	}
}

// ReleaseRuntimeConfig returns the config a release was deployed with; releases from before
// migration 0005 that were never converted fall back to the app's current settings.
func ReleaseRuntimeConfig(app *store.App, dep *store.Deployment) (RuntimeConfig, error) {
	if dep.RuntimeConfig == "" {
		return RuntimeConfigOf(app), nil
	}
	var rc RuntimeConfig
	if err := json.Unmarshal([]byte(dep.RuntimeConfig), &rc); err != nil {
		return rc, fmt.Errorf("release r%d has an unreadable runtime config: %w", dep.ReleaseNumber, err)
	}
	return rc, nil
}

func (rc RuntimeConfig) json() string {
	b, _ := json.Marshal(rc)
	return string(b)
}

// EnvFilePath is where a release's runtime env file lives while the release runs (0600).
func EnvFilePath(envDir string, app name.Unit, release int) string {
	return filepath.Join(envDir, fmt.Sprintf("%s-r%d.env", app, release))
}

// ContainerSpecFor builds the Quadlet spec of one release. The deploy engine and the startup
// reconciler (DEP-10) both use it, so a re-rendered unit is identical to the deployed one.
func ContainerSpecFor(app *store.App, release int, image string, rc RuntimeConfig, envFile string) quadlet.ContainerSpec {
	var addCaps []string
	for _, c := range strings.Split(rc.AddCapabilities, ",") {
		if c = strings.TrimSpace(c); c != "" {
			addCaps = append(addCaps, c)
		}
	}
	var healthPath, healthCmd string
	if rc.HealthPath != nil {
		healthPath = *rc.HealthPath
	}
	if rc.HealthCmd != nil {
		healthCmd = *rc.HealthCmd
	}
	var command []string
	if rc.Command != nil {
		command, _ = quadlet.SplitCommand(*rc.Command) // checked when saved (APP-12) and again by the deploy
	}
	oldAlias := "" // after a rename, releases that were started with the old address still work (APP-17)
	if string(app.UnitName) != app.Name {
		oldAlias = name.NetworkAlias(string(app.UnitName))
	}
	return quadlet.ContainerSpec{
		AppName:       app.UnitName,
		ReleaseNumber: release,
		Image:         image,
		Network:       name.BridgeNetworkName(),
		NetworkAlias:  name.NetworkAlias(app.Name),
		OldAlias:      oldAlias,
		Command:       command,
		Port:          rc.Port,
		Limits:        quadlet.Limits{Memory: rc.MemoryLimit, CPUs: rc.CPULimit, PidsLimit: rc.PidsLimit},
		Health: quadlet.HealthSpec{
			Type:          rc.HealthType,
			Path:          healthPath,
			Cmd:           healthCmd,
			TimeoutSec:    rc.HealthTimeoutSec,
			NotifyHealthy: rc.HealthType == "cmd",
		},
		ReadOnlyRoot:     rc.ReadOnlyRoot,
		DropCapabilities: true,
		AddCapabilities:  addCaps,
		EnvFile:          envFile,
	}
}
