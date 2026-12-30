package quadlet

import (
	"fmt"
	"strconv"
	"strings"

	"dermaga/internal/name"
)

// networkValue is the Network= value of a join. A project's network is named by its unit file, so that
// systemd starts it first; web may belong to someone else and is named as it is (DEC-17).
func networkValue(j NetworkJoin) string {
	v := j.Name
	if strings.HasPrefix(v, name.ProjectNetworkPrefix) {
		v = NetworkFileName(v)
	}
	for i, a := range j.Aliases {
		if i == 0 {
			v += ":alias=" + a
		} else {
			v += ",alias=" + a
		}
	}
	return v
}

// SetNetworks returns a rendered container unit with other networks and everything else as it was.
func SetNetworks(unit string, joins []NetworkJoin) string {
	lines := make([]string, len(joins))
	for i, j := range joins {
		lines[i] = "Network=" + networkValue(j)
	}
	return replaceNetworks(unit, lines)
}

// SetOldNetwork returns a unit the way dermaga before v0.18 wrote it: only in web, under its names there.
func SetOldNetwork(unit string, aliases []string) string {
	lines := []string{"Network=" + name.BridgeNetworkName()}
	for _, a := range aliases {
		lines = append(lines, "NetworkAlias="+a)
	}
	return replaceNetworks(unit, lines)
}

func replaceNetworks(unit string, with []string) string {
	var out []string
	for line := range strings.SplitSeq(unit, "\n") {
		if strings.HasPrefix(line, "Network=") || strings.HasPrefix(line, "NetworkAlias=") {
			out = append(out, with...)
			with = nil
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// EffectivePidsLimit returns the container PID limit, falling back to 128 when unset.
func EffectivePidsLimit(pids int) int {
	if pids <= 0 {
		return 128
	}
	return pids
}

// RenderContainer renders a validated ContainerSpec into a Quadlet .container unit.
func RenderContainer(spec ContainerSpec) ([]byte, error) {
	if err := ValidateContainerSpec(spec); err != nil {
		return nil, fmt.Errorf("validating container spec: %w", err)
	}

	pidsLimit := EffectivePidsLimit(spec.Limits.PidsLimit)

	stopTimeout := spec.StopTimeoutSec
	if stopTimeout <= 0 {
		stopTimeout = 10
	}

	restartSec := spec.RestartSec
	if restartSec == "" {
		restartSec = "1s"
	}
	restartSteps := spec.RestartSteps
	if restartSteps <= 0 {
		restartSteps = 3
	}
	restartMaxDelay := spec.RestartMaxDelay
	if restartMaxDelay == "" {
		restartMaxDelay = "8s"
	}

	startTimeout := spec.Health.TimeoutSec
	if startTimeout <= 0 {
		startTimeout = 30
	}

	doc := iniDocument{
		HeaderComment: ContainerMarker(spec.AppName),
	}

	// [Unit]
	unitSec := doc.addSection("Unit")
	unitSec.add("Description", fmt.Sprintf("dermaga app %s release %d", spec.AppName, spec.ReleaseNumber))

	// [Container]
	contSec := doc.addSection("Container")
	contSec.add("ContainerName", name.AppContainerName(spec.AppName, spec.ReleaseNumber))
	contSec.add("Image", spec.Image)
	for _, j := range spec.Networks {
		contSec.add("Network", networkValue(j))
	}
	// A tiny init (catatonit) is PID 1, so apps that never handle SIGTERM still stop at once
	// after the drain instead of waiting for SIGKILL (owner decision, DEC-34).
	contSec.add("RunInit", "true")

	var podmanArgs []string
	if spec.Limits.Memory != "" {
		podmanArgs = append(podmanArgs, "--memory="+spec.Limits.Memory)
	}
	if spec.Limits.CPUs != "" {
		podmanArgs = append(podmanArgs, "--cpus="+spec.Limits.CPUs)
	}
	if len(podmanArgs) > 0 {
		contSec.add("PodmanArgs", strings.Join(podmanArgs, " "))
	}

	contSec.add("PidsLimit", strconv.Itoa(pidsLimit))
	contSec.add("NoNewPrivileges", "true")

	if spec.DropCapabilities {
		contSec.add("DropCapability", "ALL")
	}
	if len(spec.AddCapabilities) > 0 {
		contSec.add("AddCapability", strings.Join(spec.AddCapabilities, " "))
	}

	if spec.ReadOnlyRoot {
		contSec.add("ReadOnly", "true")
		contSec.add("ReadOnlyTmpfs", "true")
	}

	if spec.EnvFile != "" {
		contSec.add("EnvironmentFile", spec.EnvFile)
	}
	for _, v := range spec.Volumes {
		opts := "U"
		if v.ReadOnly {
			opts = "ro,U" // proven on dermaga-vm: owner is the container user, writes refused (VOL-8)
		}
		contSec.add("Volume", fmt.Sprintf("%s:%s:%s", name.VolumeQuadletFilename(v.VolumeName), v.MountPath, opts))
	}
	if len(spec.Command) > 0 {
		contSec.add("Exec", execValue(spec.Command))
	}

	contSec.add("StopTimeout", strconv.Itoa(stopTimeout))

	if spec.Health.Cmd != "" {
		// Escape '%' to '%%' to prevent unintended systemd specifier expansion (%h, %u, %20)
		escapedCmd := strings.ReplaceAll(spec.Health.Cmd, "%", "%%")
		contSec.add("HealthCmd", escapedCmd)
	}
	if spec.Health.NotifyHealthy || spec.Health.Cmd != "" {
		contSec.add("Notify", "healthy")
	}

	// [Quadlet] - CRITICAL: DefaultDependencies=false eliminates the 90s boot delay (DEC-06)
	quadletSec := doc.addSection("Quadlet")
	quadletSec.add("DefaultDependencies", "false")

	// [Service]
	srvSec := doc.addSection("Service")
	srvSec.add("Restart", "on-failure")
	srvSec.add("RestartSec", restartSec)
	srvSec.add("RestartSteps", strconv.Itoa(restartSteps))
	srvSec.add("RestartMaxDelaySec", restartMaxDelay)
	srvSec.add("TimeoutStartSec", strconv.Itoa(startTimeout))
	srvSec.add("TimeoutStopSec", strconv.Itoa(stopTimeout+10))

	// [Install]
	instSec := doc.addSection("Install")
	instSec.add("WantedBy", "default.target")

	return doc.render()
}

// RenderNetwork renders a validated NetworkSpec into a Quadlet .network unit.
func RenderNetwork(spec NetworkSpec) ([]byte, error) {
	if err := ValidateNetworkSpec(spec); err != nil {
		return nil, fmt.Errorf("validating network spec: %w", err)
	}

	doc := iniDocument{
		HeaderComment: NetworkMarker(spec.NetworkName),
	}

	// [Network]
	netSec := doc.addSection("Network")
	netSec.add("NetworkName", spec.NetworkName)
	if spec.Strict {
		netSec.add("Options", "isolate=strict")
	}

	// [Quadlet] - CRITICAL: DefaultDependencies=false eliminates the 90s boot delay (DEC-06)
	quadletSec := doc.addSection("Quadlet")
	quadletSec.add("DefaultDependencies", "false")

	return doc.render()
}

// RenderVolume renders a validated VolumeSpec into a Quadlet .volume unit (VOL-1).
func RenderVolume(spec VolumeSpec) ([]byte, error) {
	if err := ValidateVolumeSpec(spec); err != nil {
		return nil, fmt.Errorf("validating volume spec: %w", err)
	}

	doc := iniDocument{
		HeaderComment: VolumeMarker(spec.VolumeName),
	}

	// [Volume]
	volSec := doc.addSection("Volume")
	volSec.add("VolumeName", name.VolumePodmanName(spec.VolumeName))

	// [Quadlet] - CRITICAL: DefaultDependencies=false eliminates the 90s boot delay (DEC-06)
	quadletSec := doc.addSection("Quadlet")
	quadletSec.add("DefaultDependencies", "false")

	return doc.render()
}

// ContainerMarker returns the explicit ownership marker comment for an app container unit.
func ContainerMarker(app name.Unit) string {
	return fmt.Sprintf("# managed by dermaga; app=%s", app)
}

// NetworkMarker returns the explicit ownership marker comment for a network unit.
func NetworkMarker(networkName string) string {
	return fmt.Sprintf("# managed by dermaga; network=%s", networkName)
}

// HasContainerMarker reports whether content contains the container ownership marker for app.
func HasContainerMarker(content string, app name.Unit) bool {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return false
	}
	expected := ContainerMarker(app)
	for i := 0; i < len(lines) && i < 3; i++ {
		line := strings.TrimSpace(lines[i])
		if line == expected || strings.HasPrefix(line, "# managed by dermaga; app="+string(app)) {
			return true
		}
	}
	return false
}

// HasNetworkMarker reports whether content contains the network ownership marker for networkName.
func HasNetworkMarker(content, networkName string) bool {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return false
	}
	expected := NetworkMarker(networkName)
	for i := 0; i < len(lines) && i < 3; i++ {
		if strings.TrimSpace(lines[i]) == expected {
			return true
		}
	}
	return false
}

// VolumeMarker returns the explicit ownership marker comment for a volume unit.
func VolumeMarker(volName string) string {
	return fmt.Sprintf("# managed by dermaga; volume=%s", volName)
}

// HasVolumeMarker reports whether content contains the volume ownership marker for volName.
func HasVolumeMarker(content, volName string) bool {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return false
	}
	expected := VolumeMarker(volName)
	for i := 0; i < len(lines) && i < 3; i++ {
		if strings.TrimSpace(lines[i]) == expected {
			return true
		}
	}
	return false
}

// HasAnyMarker reports whether content contains any dermaga management marker.
func HasAnyMarker(content string) bool {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return false
	}
	for i := 0; i < len(lines) && i < 3; i++ {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "# managed by dermaga") {
			return true
		}
	}
	return false
}

// UnitFileName returns the Quadlet filename for an app release container (e.g. "app-demo-r1.container").
func UnitFileName(app name.Unit, releaseNumber int) string {
	return fmt.Sprintf("%s.container", strings.TrimSuffix(name.AppServiceName(app, releaseNumber), ".service"))
}

// NetworkFileName returns the Quadlet filename for a network (e.g. "web.network").
func NetworkFileName(networkName string) string {
	return fmt.Sprintf("%s.network", networkName)
}
