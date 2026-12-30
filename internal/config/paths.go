package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// DefaultPaths returns standard XDG paths for dermaga files.
type Paths struct {
	DBPath            string
	KeyPath           string
	SocketDir         string
	DaemonSock        string
	PanelSock         string
	QuadletDir        string
	UserUnitDir       string
	TraefikDir        string
	TraefikDynamicDir string
	MirrorsDir        string
	BuildsDir         string
	EnvDir            string
	UploadsDir        string // resumable uploads while they are received (VOL-9)
	PreRestoreDir     string // the last pre-restore dump of each database (DB-10)
	BackupsDir        string // local database backup copies ("This server", v0.17.1)
	PicturesDir       string // one website picture per app
}

// ResolvePaths resolves all standard directories according to XDG specifications.
func ResolvePaths() Paths {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "/home/server"
	}

	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		dataHome = filepath.Join(home, ".local", "share")
	}

	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}

	cacheHome := os.Getenv("XDG_CACHE_HOME")
	if cacheHome == "" {
		cacheHome = filepath.Join(home, ".cache")
	}

	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = fmt.Sprintf("/run/user/%d", os.Getuid())
		if _, err := os.Stat(runtimeDir); err != nil {
			runtimeDir = filepath.Join(home, ".local", "run")
		}
	}

	socketDir := filepath.Join(runtimeDir, "dermaga")

	return Paths{
		DBPath:            filepath.Join(dataHome, "dermaga", "dermaga.db"),
		KeyPath:           filepath.Join(configHome, "dermaga", "master.key"),
		SocketDir:         socketDir,
		DaemonSock:        filepath.Join(socketDir, "daemon.sock"),
		PanelSock:         filepath.Join(socketDir, "panel.sock"),
		QuadletDir:        filepath.Join(configHome, "containers", "systemd"),
		UserUnitDir:       filepath.Join(configHome, "systemd", "user"),
		TraefikDir:        filepath.Join(dataHome, "dermaga", "traefik"),
		TraefikDynamicDir: filepath.Join(dataHome, "dermaga", "traefik", "dynamic"),
		MirrorsDir:        filepath.Join(cacheHome, "dermaga", "mirrors"),
		BuildsDir:         filepath.Join(cacheHome, "dermaga", "builds"),
		EnvDir:            filepath.Join(dataHome, "dermaga", "env"),
		UploadsDir:        filepath.Join(dataHome, "dermaga", "uploads"),
		PreRestoreDir:     filepath.Join(dataHome, "dermaga", "pre-restore"),
		BackupsDir:        filepath.Join(dataHome, "dermaga", "backups"),
		PicturesDir:       filepath.Join(dataHome, "dermaga", "pictures"),
	}
}

// EnsureDirs creates all standard dermaga directories with restrictive permissions
// for directories that hold secrets, keys, or sockets.
func EnsureDirs(p Paths) error {
	dirs := []struct {
		path string
		perm os.FileMode
	}{
		{filepath.Dir(p.DBPath), 0700},
		{filepath.Dir(p.KeyPath), 0700},
		{p.SocketDir, 0700},
		{p.QuadletDir, 0755},
		{p.UserUnitDir, 0755},
		{p.TraefikDir, 0755},
		{p.TraefikDynamicDir, 0755},
		{p.MirrorsDir, 0700},
		{p.BuildsDir, 0700},
		{p.EnvDir, 0700},
		{p.UploadsDir, 0700},
		{p.PreRestoreDir, 0700},
		{p.BackupsDir, 0700},
		{p.PicturesDir, 0700},
	}
	for _, d := range dirs {
		if d.path == "" || d.path == "." {
			continue
		}
		if err := os.MkdirAll(d.path, d.perm); err != nil {
			return fmt.Errorf("creating directory %q: %w", d.path, err)
		}
	}
	return nil
}
