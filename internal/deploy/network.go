package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// AppNetworks lists where an app's container is attached (NET-1): the network of its project, where it
// answers to its name and to the unit name that references hold (APP-17), and web when Traefik must reach it.
func AppNetworks(app *store.App) []quadlet.NetworkJoin {
	return networksOf(app.ProjectID, app.ProjectNetwork, aliases(app.Name, string(app.UnitName)), webNames(app.WebName, string(app.UnitName)), !app.InternalOnly)
}

// DatabaseNetworks lists where a database's container is attached.
func DatabaseNetworks(db *store.Database) []quadlet.NetworkJoin {
	return networksOf(db.ProjectID, db.ProjectNetwork, aliases(db.Name), webNames(db.WebName, string(db.UnitName)), false)
}

// webNames are the names a part has in web while its project shares it: the one from before v0.18, or none.
func webNames(old bool, unit string) []string {
	if !old {
		return nil
	}
	return aliases(unit)
}

func aliases(names ...string) []string {
	var out []string
	for _, n := range names {
		if a := name.NetworkAlias(n); a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

func networksOf(projectID, state string, names, inWeb []string, public bool) []quadlet.NetworkJoin {
	own := quadlet.NetworkJoin{Name: name.ProjectNetworkName(projectID), Aliases: names}
	web := quadlet.NetworkJoin{Name: name.BridgeNetworkName()}
	switch {
	case state == store.NetworkShared: // as before v0.18, until no other project needs it there
		web.Aliases = inWeb
		return []quadlet.NetworkJoin{own, web}
	case public:
		return []quadlet.NetworkJoin{own, web}
	}
	return []quadlet.NetworkJoin{own}
}

// ---- the networks themselves, shared with the startup reconciler ----

// ProjectNetworkUnit is the Quadlet file of a project's network: its name and content.
func ProjectNetworkUnit(projectID string) (file string, content []byte, err error) {
	n := name.ProjectNetworkName(projectID)
	content, err = quadlet.RenderNetwork(quadlet.NetworkSpec{NetworkName: n, Strict: true})
	return quadlet.NetworkFileName(n), content, err
}

// ensureProjectNetwork makes the network of a project exist, before the first container that needs it.
func (e *Engine) ensureProjectNetwork(ctx context.Context, projectID string) error {
	file, want, err := ProjectNetworkUnit(projectID)
	if err != nil {
		return err
	}
	network := name.ProjectNetworkName(projectID)
	path := filepath.Join(e.cfg.QuadletDir, file)
	have, err := e.host.ReadFile(path)
	if err == nil && !quadlet.HasNetworkMarker(string(have), network) {
		return fmt.Errorf("%s exists without dermaga's marker and is not overwritten", file)
	}
	if string(have) != string(want) {
		if err := e.host.WriteFileAtomic(path, want, 0644); err != nil {
			return fmt.Errorf("writing the project's network: %w", err)
		}
		if err := e.daemonReload(ctx); err != nil {
			return err
		}
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "start", name.NetworkServiceName(network)); err != nil {
		return fmt.Errorf("creating the project's network: %w", err)
	}
	// "podman network prune" removes the network of a project that is stopped, and its unit does not notice.
	if _, err := e.host.RunCommand(ctx, "podman", "network", "exists", network); err != nil {
		if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "restart", name.NetworkServiceName(network)); err != nil {
			return fmt.Errorf("creating the project's network again: %w", err)
		}
	}
	return nil
}

func (e *Engine) daemonReload(ctx context.Context) error {
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload: %w", err)
	}
	return nil
}

// RemoveProjectNetwork removes the network of a deleted project. What stays behind is an empty network;
// the reconciler tries its file again at the next start.
func (e *Engine) RemoveProjectNetwork(ctx context.Context, projectID string) error {
	return RemoveNetwork(ctx, e.host, e.cfg.QuadletDir, name.ProjectNetworkName(projectID))
}

// RemoveNetwork removes a project's network and its unit file. A file without dermaga's marker stays.
func RemoveNetwork(ctx context.Context, h host.Host, quadletDir, network string) error {
	path := filepath.Join(quadletDir, quadlet.NetworkFileName(network))
	data, err := h.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !quadlet.HasNetworkMarker(string(data), network) {
		return fmt.Errorf("%s has no dermaga marker", filepath.Base(path))
	}
	_, _ = h.RunCommand(ctx, "systemctl", "--user", "stop", name.NetworkServiceName(network))
	if _, err := h.RunCommand(ctx, "podman", "network", "rm", network); err != nil {
		if _, exists := h.RunCommand(ctx, "podman", "network", "exists", network); exists == nil {
			return fmt.Errorf("removing network %s: %w", network, err)
		}
	}
	if err := h.Remove(path); err != nil {
		return err
	}
	_, err = h.RunCommand(ctx, "systemctl", "--user", "daemon-reload")
	return err
}

// NetworkIsStrict says whether a network is closed to the other projects. A normal network, and one with
// isolate=true, are not: a container in two networks is let through (NET-1).
func NetworkIsStrict(ctx context.Context, h host.Host, network string) (bool, error) {
	out, err := h.RunCommand(ctx, "podman", "network", "inspect", "--format", `{{index .Options "isolate"}}`, network)
	if err != nil {
		return false, fmt.Errorf("reading network %s: %w", network, err)
	}
	return strings.TrimSpace(string(out)) == "strict", nil
}

// networkDNS is the name server of a project's network, for the test before going live: a private app has
// no name in web. "" means unknown, and the probe then asks web.
func (e *Engine) networkDNS(ctx context.Context, projectID string) string {
	out, err := e.host.RunCommand(ctx, "podman", "network", "inspect", "--format", "{{(index .Subnets 0).Gateway}}", name.ProjectNetworkName(projectID))
	if addr, perr := netip.ParseAddr(strings.TrimSpace(string(out))); err == nil && perr == nil {
		return netip.AddrPortFrom(addr, 53).String()
	}
	return ""
}

// ---- the networks of a running container ----

type containerNetwork struct {
	IPAddress string
	Aliases   []string
}

func (e *Engine) containerNetworks(ctx context.Context, container string) (map[string]containerNetwork, error) {
	out, err := e.host.RunCommand(ctx, "podman", "inspect", "--type", "container", "--format", "{{json .NetworkSettings.Networks}}", container)
	if err != nil {
		return nil, fmt.Errorf("reading the networks of %s: %w", container, err)
	}
	var nets map[string]containerNetwork
	if err := json.Unmarshal(out, &nets); err != nil {
		return nil, fmt.Errorf("reading the networks of %s: %w", container, err)
	}
	return nets, nil
}

// Podman itself adds the short ID and the name of the container to its aliases.
var containerIDAlias = regexp.MustCompile(`^[0-9a-f]{12}$`)

func sameAliases(have, want []string, container string) bool {
	have = slices.DeleteFunc(slices.Clone(have), func(a string) bool { return a == container || containerIDAlias.MatchString(a) })
	slices.Sort(have)
	want = slices.Sorted(slices.Values(want))
	return slices.Equal(slices.Compact(have), want)
}

// attach moves a running container to exactly the networks in want, without a restart. A network it is in
// under other names is left and joined again at the same address, so its connections go on. It joins
// before it leaves, and running it again finishes one that was cut off.
func (e *Engine) attach(ctx context.Context, container string, want []quadlet.NetworkJoin) error {
	have, err := e.containerNetworks(ctx, container)
	if err != nil {
		return err
	}
	if err := e.joinAll(ctx, container, have, want); err != nil {
		return err
	}
	for _, n := range slices.Sorted(maps.Keys(have)) {
		ours := n == name.BridgeNetworkName() || strings.HasPrefix(n, name.ProjectNetworkPrefix)
		if !ours || slices.ContainsFunc(want, func(j quadlet.NetworkJoin) bool { return j.Name == n }) {
			continue
		}
		if _, err := e.host.RunCommand(ctx, "podman", "network", "disconnect", n, container); err != nil {
			return fmt.Errorf("taking %s out of network %s: %w", container, n, err)
		}
		if err := e.closeOldConnections(ctx, container, have[n].IPAddress); err != nil {
			return err
		}
	}
	return nil
}

// join puts a running container in the networks in want and leaves the others as they are.
func (e *Engine) join(ctx context.Context, container string, want []quadlet.NetworkJoin) error {
	have, err := e.containerNetworks(ctx, container)
	if err != nil {
		return err
	}
	return e.joinAll(ctx, container, have, want)
}

func (e *Engine) joinAll(ctx context.Context, container string, have map[string]containerNetwork, want []quadlet.NetworkJoin) error {
	for _, j := range want {
		old, in := have[j.Name]
		if in && sameAliases(old.Aliases, j.Aliases, container) {
			continue
		}
		args := []string{"network", "connect"}
		for _, a := range j.Aliases {
			args = append(args, "--alias", a)
		}
		withIP := args
		if in {
			if _, err := e.host.RunCommand(ctx, "podman", "network", "disconnect", j.Name, container); err != nil {
				return fmt.Errorf("taking %s out of network %s: %w", container, j.Name, err)
			}
			withIP = append(slices.Clone(args), "--ip", old.IPAddress)
		}
		_, err := e.host.RunCommand(ctx, "podman", append(slices.Clone(withIP), j.Name, container)...)
		if err != nil && in { // the address was taken in between: any address is better than none
			_, err = e.host.RunCommand(ctx, "podman", append(slices.Clone(args), j.Name, container)...)
		}
		if err != nil {
			return fmt.Errorf("putting %s in network %s: %w", container, j.Name, err)
		}
	}
	return nil
}

type runningContainer struct{ name, pid, webIP string }

// runningContainers lists every container that runs, dermaga's or not.
func (e *Engine) runningContainers(ctx context.Context) ([]runningContainer, error) {
	out, err := e.host.RunCommand(ctx, "podman", "ps", "--format", "{{.Names}} {{.Pid}}")
	if err != nil {
		return nil, fmt.Errorf("listing the containers: %w", err)
	}
	var list []runningContainer
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] != "0" {
			list = append(list, runningContainer{name: f[0], pid: f[1]})
		}
	}
	return list, nil
}

func (e *Engine) ss(ctx context.Context, pid string, args ...string) (string, error) {
	out, err := e.host.RunCommand(ctx, "podman", append([]string{"unshare", "nsenter", "-t", pid, "-n", "ss"}, args...)...)
	return string(out), err
}

// closeOldConnections ends the connections of a container over an address it no longer has. Without this
// both sides wait for each other, for 35 s and more, instead of connecting again at the new address. A part
// whose connection stays is started again.
func (e *Engine) closeOldConnections(ctx context.Context, container, oldIP string) error {
	if oldIP == "" {
		return nil
	}
	running, err := e.runningContainers(ctx)
	if err != nil {
		return err
	}
	var stuck []string
	for _, c := range running {
		side := "dst"
		if c.name == container {
			side = "src"
		}
		_, killErr := e.ss(ctx, c.pid, "-K", "-H", "-t", side, oldIP)
		left, err := e.ss(ctx, c.pid, "-H", "-t", "-n", "state", "established", side, oldIP)
		if c.name != container && (killErr != nil || err != nil || strings.TrimSpace(left) != "") {
			stuck = append(stuck, c.name)
		}
	}
	for _, c := range stuck {
		if !strings.HasPrefix(c, name.AppPrefix) && !strings.HasPrefix(c, name.DatabasePrefix) {
			continue
		}
		if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "restart", c+".service"); err != nil {
			return fmt.Errorf("starting %s again after its connection to %s was cut: %w", c, container, err)
		}
	}
	return nil
}
