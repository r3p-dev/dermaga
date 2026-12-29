package quadlet

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"dermaga/internal/name"
)

var (
	// imageRefRegex enforces safe container image reference syntax without shell metacharacters
	imageRefRegex = regexp.MustCompile(`^[a-zA-Z0-9_.\-/:@]+$`)

	// memoryRegex validates cgroup memory strings e.g. 128m, 1g, 512k
	memoryRegex = regexp.MustCompile(`^[1-9][0-9]*[kKmMgG]?$`)

	// cpusRegex validates cpu limit strings e.g. 1, 0.5, 2.5
	cpusRegex = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

	// capRegex validates Linux capability names (e.g. NET_BIND_SERVICE, CHOWN)
	capRegex = regexp.MustCompile(`^[A-Z0-9_]+$`)
)

// validateNetworks checks where a container is attached, and its names there (NET-1, NET-3). A container
// without a network would get Podman's own default, so there must be one.
func validateNetworks(joins []NetworkJoin) error {
	if len(joins) == 0 {
		return errors.New("a container needs a network")
	}
	for _, j := range joins {
		if j.Name == "" || strings.ContainsAny(j.Name, " \t\r\n\x00%\\`'\"$;|&<>:,") {
			return fmt.Errorf("invalid network name %q", j.Name)
		}
		for _, alias := range j.Aliases {
			if err := name.Validate(alias); err != nil {
				return fmt.Errorf("invalid network alias: %w", err)
			}
			if why := name.AliasConflict(alias); why != "" {
				return fmt.Errorf("invalid network alias %q: %s", alias, why)
			}
		}
	}
	return nil
}

// ValidateContainerSpec validates all fields of a ContainerSpec against SEC-16–SEC-19 rules.
func ValidateContainerSpec(spec ContainerSpec) error {
	if err := name.Validate(string(spec.AppName)); err != nil {
		return fmt.Errorf("invalid app name: %w", err)
	}
	if spec.ReleaseNumber <= 0 {
		return fmt.Errorf("release number must be positive, got %d", spec.ReleaseNumber)
	}
	if err := validateImage(spec.Image); err != nil {
		return err
	}
	if err := validateNetworks(spec.Networks); err != nil {
		return err
	}
	if spec.Port < 0 || spec.Port > 65535 {
		return fmt.Errorf("port out of range [0, 65535]: %d", spec.Port)
	}

	if err := validateLimits(spec.Limits); err != nil {
		return err
	}
	if err := ValidateCommand(spec.Command); err != nil {
		return err
	}

	for _, cap := range spec.AddCapabilities {
		if !capRegex.MatchString(cap) {
			return fmt.Errorf("invalid capability name %q", cap)
		}
	}

	if err := validateEnvFile(spec.EnvFile); err != nil {
		return err
	}

	if spec.Health.Type != "" {
		switch spec.Health.Type {
		case "http", "cmd", "none":
			// valid
		default:
			return fmt.Errorf("unsupported health type %q (must be http, cmd, or none)", spec.Health.Type)
		}
	}
	if spec.Health.Cmd != "" {
		if strings.ContainsAny(spec.Health.Cmd, "\r\n\x00") {
			return fmt.Errorf("health command contains newline or null byte")
		}
		if strings.HasSuffix(strings.TrimRight(spec.Health.Cmd, " \t"), "\\") {
			return fmt.Errorf("health command must not end with a backslash")
		}
	}

	seenVols := make(map[string]bool, len(spec.Volumes))
	seenPaths := make(map[string]bool, len(spec.Volumes))
	for _, v := range spec.Volumes {
		if err := name.Validate(v.VolumeName); err != nil {
			return fmt.Errorf("invalid volume name %q: %w", v.VolumeName, err)
		}
		if err := ValidateMountPath(v.MountPath); err != nil {
			return err
		}
		if seenVols[v.VolumeName] {
			return fmt.Errorf("duplicate volume %q on container", v.VolumeName)
		}
		seenVols[v.VolumeName] = true
		if seenPaths[v.MountPath] {
			return fmt.Errorf("duplicate mount path %q on container", v.MountPath)
		}
		seenPaths[v.MountPath] = true
	}

	return nil
}

func validateImage(image string) error {
	if image == "" {
		return fmt.Errorf("image must not be empty")
	}
	if !imageRefRegex.MatchString(image) || strings.ContainsAny(image, " \t\r\n`'\"$;|&<>") {
		return fmt.Errorf("invalid image reference %q: contains illegal characters", image)
	}
	return nil
}

func validateLimits(limits Limits) error {
	if limits.Memory != "" && !memoryRegex.MatchString(limits.Memory) {
		return fmt.Errorf("invalid memory limit %q (must match pattern like 256m, 1g)", limits.Memory)
	}
	if limits.CPUs != "" && !cpusRegex.MatchString(limits.CPUs) {
		return fmt.Errorf("invalid CPUs limit %q (must match pattern like 1.0, 0.5)", limits.CPUs)
	}
	if limits.PidsLimit < 0 {
		return fmt.Errorf("pids limit cannot be negative: %d", limits.PidsLimit)
	}
	return nil
}

func validateEnvFile(envFile string) error {
	if envFile != "" {
		if !filepath.IsAbs(envFile) {
			return fmt.Errorf("env file path must be absolute: %q", envFile)
		}
		if strings.ContainsAny(envFile, "\r\n\x00%`'\"$;|&<>") {
			return fmt.Errorf("env file path contains illegal characters: %q", envFile)
		}
		if strings.HasSuffix(strings.TrimRight(envFile, " \t"), "\\") {
			return fmt.Errorf("env file path must not end with a backslash")
		}
	}
	return nil
}

var reservedMountPaths = map[string]bool{
	"/":        true,
	"/etc":     true,
	"/proc":    true,
	"/sys":     true,
	"/dev":     true,
	"/run":     true,
	"/var/run": true,
	"/usr":     true,
	"/bin":     true,
	"/sbin":    true,
	"/lib":     true,
	"/lib64":   true,
}

// ValidateMountPath checks that a container volume mount path is safe, absolute, clean, and non-reserved (VOL-2).
func ValidateMountPath(mountPath string) error {
	if mountPath == "" {
		return fmt.Errorf("mount path must not be empty")
	}
	if strings.ContainsAny(mountPath, " \t\r\n\x00%\\:'\"$;|&<>") {
		return fmt.Errorf("mount path %q contains illegal characters", mountPath)
	}
	if !path.IsAbs(mountPath) {
		return fmt.Errorf("mount path %q must be absolute", mountPath)
	}
	cleaned := path.Clean(mountPath)
	if cleaned != mountPath {
		return fmt.Errorf("mount path %q must be clean (use %q)", mountPath, cleaned)
	}
	if reservedMountPaths[cleaned] {
		return fmt.Errorf("mount path %q is a reserved system path", mountPath)
	}
	for _, prefix := range []string{"/proc/", "/sys/", "/dev/"} {
		if strings.HasPrefix(cleaned, prefix) {
			return fmt.Errorf("mount path %q is under a reserved system path", mountPath)
		}
	}
	return nil
}

// ValidateVolumeSpec validates a VolumeSpec (VOL-1).
func ValidateVolumeSpec(spec VolumeSpec) error {
	if err := name.Validate(spec.VolumeName); err != nil {
		return fmt.Errorf("invalid volume name: %w", err)
	}
	return nil
}

// ValidateNetworkSpec validates a NetworkSpec.
func ValidateNetworkSpec(spec NetworkSpec) error {
	if spec.NetworkName == "" {
		return fmt.Errorf("network name must not be empty")
	}
	if strings.ContainsAny(spec.NetworkName, " \t\r\n\x00%\\`'\"$;|&<>") {
		return fmt.Errorf("invalid network name %q", spec.NetworkName)
	}
	return nil
}

var allowedCapabilities = map[string]bool{
	"AUDIT_WRITE":      true,
	"CHOWN":            true,
	"DAC_OVERRIDE":     true,
	"FOWNER":           true,
	"FSETID":           true,
	"KILL":             true,
	"MKNOD":            true,
	"NET_BIND_SERVICE": true,
	"NET_RAW":          true,
	"SETFCAP":          true,
	"SETGID":           true,
	"SETPCAP":          true,
	"SETUID":           true,
	"SYS_CHROOT":       true,
}

// ValidateAllowedCapabilities checks that every capability is syntactically valid and in the allowlist.
// Used when creating or updating app settings so existing apps with older capabilities still reconcile/redeploy.
func ValidateAllowedCapabilities(caps []string) error {
	for _, cap := range caps {
		if !capRegex.MatchString(cap) {
			return fmt.Errorf("invalid capability name %q", cap)
		}
		if !allowedCapabilities[cap] {
			return fmt.Errorf("capability %q is not in the allowlist", cap)
		}
	}
	return nil
}

// NonAllowlistedCapabilities returns capabilities from caps that are outside allowedCapabilities.
func NonAllowlistedCapabilities(caps []string) []string {
	var out []string
	for _, c := range caps {
		c = strings.TrimSpace(c)
		if c != "" && !allowedCapabilities[c] {
			out = append(out, c)
		}
	}
	return out
}
