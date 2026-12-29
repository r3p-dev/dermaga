package quadlet

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"dermaga/internal/name"
)

// DatabaseSpec defines the parameters for a managed PostgreSQL .container unit (DB-1, DEC-56).
// It carries no password: the container reads it from the Podman secret name.DatabaseSecretName.
type DatabaseSpec struct {
	Name  string
	Image string
	// NetworkAlias is the database's name on network web (NET-1); "" for none (NET-3).
	NetworkAlias string
	MountPath    string
	DBName       string
	Username     string
	EnvFile      string
	Limits       Limits
	// CacheBytes (shared_buffers) and MaxConnections are 0 for PostgreSQL's own defaults.
	CacheBytes     int64
	MaxConnections int
	// LocalPort publishes PostgreSQL on 127.0.0.1 of the server, never on another address; 0 = closed.
	LocalPort int
	// Autostart is false for a database the user stopped, so it stays stopped after a reboot (DB-9).
	Autostart bool
}

const (
	databaseStopTimeoutSec = 30
	databasePasswordTarget = "postgres-password"
	// databaseStartTimeoutSec: at boot systemd pulls a missing image within this limit, so it is the
	// engine's pull limit (deploy.DefaultPullTimeout, 15 min) plus a minute to create and start the container.
	databaseStartTimeoutSec = 15*60 + 60
)

// sqlIdentRegex accepts PostgreSQL names that need no quoting in SQL, URLs or argument lists (DB-3).
var sqlIdentRegex = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// ValidateDatabaseIdent checks a PostgreSQL database or user name (DB-3).
func ValidateDatabaseIdent(ident string) error {
	if !sqlIdentRegex.MatchString(ident) {
		return fmt.Errorf("%q must start with a lowercase letter or underscore and contain only lowercase letters, digits and underscores (at most 63)", ident)
	}
	if strings.HasPrefix(ident, "pg_") || ident == "template0" || ident == "template1" {
		return fmt.Errorf("%q is reserved by PostgreSQL", ident)
	}
	return nil
}

// ValidateDatabaseLimits requires every limit: a database always runs with all three (DB-5).
func ValidateDatabaseLimits(l Limits) error {
	if l.Memory == "" || l.CPUs == "" || l.PidsLimit < 1 {
		return errors.New("memory, CPU and pids limits are required")
	}
	return validateLimits(l)
}

// ValidateDatabaseSpec validates every field of a DatabaseSpec (SEC-16–SEC-19).
func ValidateDatabaseSpec(spec DatabaseSpec) error {
	if err := name.ValidateDatabase(spec.Name); err != nil {
		return err
	}
	if err := validateImageAndNetwork(spec.Image, ""); err != nil {
		return err
	}
	if err := validateAlias(spec.NetworkAlias); err != nil {
		return err
	}
	if err := ValidateMountPath(spec.MountPath); err != nil {
		return err
	}
	if err := ValidateDatabaseIdent(spec.DBName); err != nil {
		return fmt.Errorf("database name: %w", err)
	}
	if err := ValidateDatabaseIdent(spec.Username); err != nil {
		return fmt.Errorf("username: %w", err)
	}
	if err := ValidateDatabaseLimits(spec.Limits); err != nil {
		return err
	}
	if spec.CacheBytes < 0 || spec.MaxConnections < 0 {
		return errors.New("cache memory and connections cannot be negative")
	}
	if spec.LocalPort != 0 && (spec.LocalPort < 1024 || spec.LocalPort > 65535) {
		return fmt.Errorf("invalid local port %d", spec.LocalPort)
	}
	return validateEnvFile(spec.EnvFile)
}

// RenderDatabase renders a validated DatabaseSpec into a Quadlet .container unit.
func RenderDatabase(spec DatabaseSpec) ([]byte, error) {
	if err := ValidateDatabaseSpec(spec); err != nil {
		return nil, fmt.Errorf("validating database spec: %w", err)
	}
	doc := iniDocument{HeaderComment: DatabaseMarker(spec.Name)}

	doc.addSection("Unit").add("Description", "dermaga database "+spec.Name)

	c := doc.addSection("Container")
	c.add("ContainerName", name.DatabaseContainerName(spec.Name))
	c.add("Image", spec.Image)
	c.add("Network", name.BridgeNetworkName())
	if spec.NetworkAlias != "" {
		c.add("NetworkAlias", spec.NetworkAlias)
	}
	c.add("RunInit", "true")
	// The image's own user: no capability is needed and Podman gives the new volume to it.
	c.add("User", "postgres")
	c.add("PodmanArgs", fmt.Sprintf("--memory=%s --cpus=%s", spec.Limits.Memory, spec.Limits.CPUs))
	c.add("PidsLimit", strconv.Itoa(spec.Limits.PidsLimit))
	c.add("NoNewPrivileges", "true")
	c.add("DropCapability", "ALL")
	c.add("EnvironmentFile", spec.EnvFile)
	c.add("Environment", "POSTGRES_DB="+spec.DBName)
	c.add("Environment", "POSTGRES_USER="+spec.Username)
	c.add("Environment", "POSTGRES_PASSWORD_FILE=/run/secrets/"+databasePasswordTarget)
	c.add("Secret", name.DatabaseSecretName(spec.Name)+",type=mount,target="+databasePasswordTarget)
	// No ":U" as for apps: a recursive chown at every start would grow with the data.
	c.add("Volume", name.VolumeQuadletFilename(name.DatabaseVolumeName(spec.Name))+":"+spec.MountPath)
	if spec.LocalPort != 0 {
		c.add("PublishPort", fmt.Sprintf("127.0.0.1:%d:5432", spec.LocalPort))
	}
	if spec.CacheBytes > 0 || spec.MaxConnections > 0 {
		exec := "postgres"
		if spec.CacheBytes > 0 {
			exec += fmt.Sprintf(" -c shared_buffers=%dkB", spec.CacheBytes>>10)
		}
		if spec.MaxConnections > 0 {
			exec += fmt.Sprintf(" -c max_connections=%d", spec.MaxConnections)
		}
		c.add("Exec", exec)
	}
	c.add("StopTimeout", strconv.Itoa(databaseStopTimeoutSec))

	doc.addSection("Quadlet").add("DefaultDependencies", "false") // DEC-06

	// No Notify=healthy: systemd would kill a long crash recovery as a start timeout, again and again.
	srv := doc.addSection("Service")
	srv.add("Restart", "on-failure")
	srv.add("RestartSec", "1s")
	srv.add("RestartSteps", "3")
	srv.add("RestartMaxDelaySec", "8s")
	srv.add("TimeoutStartSec", strconv.Itoa(databaseStartTimeoutSec))
	srv.add("TimeoutStopSec", strconv.Itoa(databaseStopTimeoutSec+10))

	if spec.Autostart {
		doc.addSection("Install").add("WantedBy", "default.target")
	}
	return doc.render()
}

// DatabaseMarker returns the ownership marker comment of a database unit.
func DatabaseMarker(dbName string) string {
	return "# managed by dermaga; database=" + dbName
}

// HasDatabaseMarker reports whether content starts with the ownership marker of dbName.
func HasDatabaseMarker(content, dbName string) bool {
	first, _, _ := strings.Cut(content, "\n")
	return first == DatabaseMarker(dbName)
}

// UnitImage returns the Image= value of a rendered container unit, "" if it has none.
func UnitImage(content string) string {
	for line := range strings.SplitSeq(content, "\n") {
		if v, ok := strings.CutPrefix(line, "Image="); ok {
			return v
		}
	}
	return ""
}

// DatabaseEnvFilePath is the env file of a database's extra variables (DB-5). It is in its own
// folder: the reconciler removes release env files it does not know from envDir.
func DatabaseEnvFilePath(envDir, dbName string) string {
	return filepath.Join(envDir, "databases", dbName+".env")
}
