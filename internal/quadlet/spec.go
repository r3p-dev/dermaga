// Package quadlet generates systemd Quadlet unit files for Podman rootless containers
// and networks, enforcing security boundaries, cgroup resource limits, and boot reliability.
package quadlet

import "dermaga/internal/name"

// ContainerSpec defines the parameters for generating a Quadlet .container unit.
type ContainerSpec struct {
	AppName          name.Unit // the app's unit name (APP-17)
	ReleaseNumber    int
	Image            string
	Networks         []NetworkJoin
	Command          []string // replaces the image's CMD (APP-12); nil keeps it
	Port             int
	Limits           Limits
	Health           HealthSpec
	ReadOnlyRoot     bool
	DropCapabilities bool
	AddCapabilities  []string
	Volumes          []VolumeMount
	EnvFile          string
	StopTimeoutSec   int
	RestartSec       string
	RestartSteps     int
	RestartMaxDelay  string
}

// Limits defines cgroup resource constraints mapped via PodmanArgs (DEC-05).
type Limits struct {
	Memory    string // e.g. "256m", "1g"
	CPUs      string // e.g. "1.0", "0.5"
	PidsLimit int    // e.g. 128
}

// HealthSpec defines container health check settings.
type HealthSpec struct {
	Type          string // "http", "cmd", "none"
	Path          string // HTTP probe path (e.g. "/health")
	Cmd           string // Shell command for cmd health check
	TimeoutSec    int    // Start timeout in seconds
	NotifyHealthy bool   // Whether to set Notify=healthy (Spike 3.5)
}

// VolumeMount defines a named volume mount inside a container (VOL-2).
type VolumeMount struct {
	VolumeName string
	MountPath  string
	ReadOnly   bool // read-only in the container (VOL-8)
}

// VolumeSpec defines the parameters for generating a Quadlet .volume unit (VOL-1).
type VolumeSpec struct {
	VolumeName string
}

// NetworkJoin attaches a container to a network, where it also answers to Aliases (NET-1).
type NetworkJoin struct {
	Name    string
	Aliases []string
}

// NetworkSpec defines the parameters for generating a Quadlet .network unit.
type NetworkSpec struct {
	NetworkName string
	// Strict closes the network to every other bridge network of the server. Podman's default only hides
	// the names, and isolate=true still lets a container that is in two networks through (NET-1).
	Strict bool
}
