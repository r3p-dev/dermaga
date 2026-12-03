// Package migrate helps move a server set up with vps-setup.sh to dermaga (MIG-1,
// docs/MIGRATING-FROM-VPS-SETUP.md).
//
// The bridge keeps the old app containers reachable through dermaga's Traefik after the cutover:
// their Traefik labels, which only vps-setup.sh's Traefik read (docker provider), become one file
// for the file provider in dermaga's dynamic folder. Every bridge router has priority 1, so a dermaga
// app for the same host takes over as soon as its route is live. Nothing in it knows any app.
package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"dermaga/internal/host"
)

// FileName is the bridge file in dermaga's Traefik dynamic folder.
const FileName = "vps-setup-bridge.yml"

// prefix keeps bridge names apart from dermaga's (app-…, default-…), which Traefik would otherwise
// drop as defined twice.
const prefix = "vps-bridge-"

// Container is one running container with Traefik labels.
type Container struct {
	Name     string
	Networks []string
	Labels   map[string]string
}

// Render turns the containers' Traefik HTTP labels into a file-provider config. Values stay the
// strings the labels hold (the file provider accepts them); comma lists become lists.
func Render(containers []Container) ([]byte, error) {
	cfg := map[string]map[string]any{"routers": {}, "middlewares": {}, "services": {}}
	var routerNames []string
	for _, c := range containers {
		if !slices.Contains(c.Networks, "web") {
			return nil, fmt.Errorf("container %s is not on network web, so dermaga's Traefik cannot reach it", c.Name)
		}
		keys := make([]string, 0, len(c.Labels))
		for k := range c.Labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		ports := map[string]string{}   // service -> port
		schemes := map[string]string{} // service -> scheme
		var routers []string
		for _, key := range keys {
			value := c.Labels[key]
			parts := strings.Split(key, ".")
			if parts[0] != "traefik" || key == "traefik.enable" || strings.HasPrefix(key, "traefik.docker.") {
				continue
			}
			if len(parts) < 5 || parts[1] != "http" {
				return nil, fmt.Errorf("container %s: label %s is not an HTTP route; move it by hand", c.Name, key)
			}
			kind, name, rest := parts[2], prefix+parts[3], parts[4:]
			switch kind {
			case "services":
				switch strings.Join(rest, ".") {
				case "loadbalancer.server.port":
					ports[name] = value
					continue
				case "loadbalancer.server.scheme":
					schemes[name] = value
					continue
				}
			case "routers":
				if !slices.Contains(routers, name) {
					routers = append(routers, name)
				}
			case "middlewares":
			default:
				return nil, fmt.Errorf("container %s: label %s is not supported", c.Name, key)
			}
			var v any = value
			switch last := rest[len(rest)-1]; {
			case kind == "routers" && len(rest) == 1 && last == "service":
				v = ref(value)
			case last == "middlewares" || last == "entrypoints":
				list := []string{}
				for _, item := range strings.Split(value, ",") {
					if item = strings.TrimSpace(item); item != "" {
						if last == "middlewares" {
							item = ref(item)
						}
						list = append(list, item)
					}
				}
				v = list
			}
			put(cfg[kind], append([]string{name}, rest...), v)
		}
		services := make([]string, 0, len(ports))
		for svc, port := range ports {
			scheme := schemes[svc]
			if scheme == "" {
				scheme = "http"
			}
			put(cfg["services"], []string{svc, "loadbalancer", "servers"}, []map[string]string{{"url": scheme + "://" + c.Name + ":" + port}})
			services = append(services, svc)
		}
		for _, key := range keys {
			if r, ok := strings.CutPrefix(key, "traefik.http.services."); ok {
				if svc := prefix + strings.SplitN(r, ".", 2)[0]; ports[svc] == "" {
					return nil, fmt.Errorf("container %s: service %s has no loadbalancer.server.port label", c.Name, strings.TrimPrefix(svc, prefix))
				}
			}
		}
		for _, name := range routers {
			r := cfg["routers"][name].(map[string]any)
			if _, ok := r["service"]; !ok {
				if len(services) != 1 {
					return nil, fmt.Errorf("container %s: router %s names no service and the container has %d; add a loadbalancer.server.port label", c.Name, strings.TrimPrefix(name, prefix), len(services))
				}
				r["service"] = services[0]
			}
			if svc, _ := r["service"].(string); strings.HasPrefix(svc, prefix) && ports[svc] == "" {
				return nil, fmt.Errorf("container %s: router %s uses service %s, which has no loadbalancer.server.port label", c.Name, strings.TrimPrefix(name, prefix), strings.TrimPrefix(svc, prefix))
			}
		}
		routerNames = append(routerNames, routers...)
	}
	for _, name := range routerNames {
		r := cfg["routers"][name].(map[string]any)
		r["priority"] = "1" // a dermaga route for the same host wins as soon as it is live
		own, _ := r["middlewares"].([]string)
		// vps-setup.sh applied its secure chain on the websecure entrypoint. dermaga's secure@file
		// also sets the default Permissions-Policy, so an app's own headers must run outside it to win;
		// everything else (redirects) runs inside it, as before.
		if hasHeaders(cfg["middlewares"], own) {
			r["middlewares"] = append(own, "secure@file")
		} else {
			r["middlewares"] = append([]string{"secure@file"}, own...)
		}
	}
	for kind, objects := range cfg {
		if len(objects) == 0 {
			delete(cfg, kind) // Traefik refuses an empty section for the whole file provider
		}
	}
	body, err := json.MarshalIndent(map[string]any{"http": cfg}, "", "  ")
	if err != nil {
		return nil, err
	}
	return []byte("# dermaga migrate bridge: vps-setup.sh's app containers, served by dermaga's Traefik until each app moves\n" + string(body) + "\n"), nil
}

// ref renames a reference to a label-defined object; one from another provider (secure@file) stays.
func ref(name string) string {
	base, provider, found := strings.Cut(name, "@")
	if found && provider != "docker" {
		return name
	}
	return prefix + base
}

func hasHeaders(middlewares map[string]any, refs []string) bool {
	for _, r := range refs {
		if m, ok := middlewares[r].(map[string]any); ok {
			if _, ok := m["headers"]; ok {
				return true
			}
		}
	}
	return false
}

func put(tree map[string]any, path []string, value any) {
	for _, p := range path[:len(path)-1] {
		next, ok := tree[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			tree[p] = next
		}
		tree = next
	}
	tree[path[len(path)-1]] = value
}

// Run writes the bridge for the running containers with Traefik labels (vps-setup.sh's Traefik
// itself excluded) into dynamicDir, or removes it when none is left.
func Run(ctx context.Context, h host.Host, dynamicDir string, w io.Writer) error {
	out, err := h.RunCommand(ctx, "podman", "ps", "--filter", "label=traefik.enable=true", "--format", "{{.Names}}")
	if err != nil {
		return fmt.Errorf("listing containers: %w: %s", err, strings.TrimSpace(string(out)))
	}
	var containers []Container
	for _, name := range strings.Fields(string(out)) {
		if name == "traefik" {
			continue
		}
		raw, err := h.RunCommand(ctx, "podman", "inspect", name)
		if err != nil {
			return fmt.Errorf("inspecting %s: %w", name, err)
		}
		var info []struct {
			Config          struct{ Labels map[string]string }
			NetworkSettings struct{ Networks map[string]json.RawMessage }
		}
		if err := json.Unmarshal(raw, &info); err != nil || len(info) != 1 {
			return fmt.Errorf("reading podman inspect of %s: %v", name, err)
		}
		c := Container{Name: name, Labels: info[0].Config.Labels}
		for n := range info[0].NetworkSettings.Networks {
			c.Networks = append(c.Networks, n)
		}
		containers = append(containers, c)
	}
	path := filepath.Join(dynamicDir, FileName)
	if len(containers) == 0 {
		if err := h.Remove(path); err == nil {
			fmt.Fprintf(w, "No container with Traefik labels is running any more; removed %s.\n", path)
		} else if os.IsNotExist(err) {
			fmt.Fprintln(w, "No container with Traefik labels is running; there is nothing to bridge.")
		} else {
			return fmt.Errorf("removing %s: %w", path, err)
		}
		return nil
	}
	data, err := Render(containers)
	if err != nil {
		return err
	}
	if err := h.WriteFileAtomic(path, data, 0600); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	fmt.Fprintf(w, "Wrote %s. dermaga's Traefik serves these routes of the old containers:\n", path)
	for _, c := range containers {
		for _, key := range sortedKeys(c.Labels) {
			if r, ok := strings.CutPrefix(key, "traefik.http.routers."); ok && strings.HasSuffix(r, ".rule") {
				fmt.Fprintf(w, "  %s: %s\n", strings.TrimSuffix(r, ".rule"), c.Labels[key])
			}
		}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
