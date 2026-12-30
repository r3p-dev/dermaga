package doctor

import (
	"context"
	"fmt"
	"strings"

	"dermaga/internal/deploy"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

// ProjectNetworks checks that every project has a network of its own that is really closed to the others
// (NET-1). Podman makes a network once: one that exists without isolate=strict stays open, whatever its
// unit file says.
func (c Checker) ProjectNetworks(ctx context.Context) Result {
	const checkName = "project networks"
	projects, err := c.Store.ListProjects(ctx)
	if err != nil {
		return Result{Name: checkName, Status: Warn, Detail: fmt.Sprintf("could not read the projects: %v", err),
			Fix: "Check the dermaga database and logs."}
	}
	var open, shared, networks []string
	checked := 0
	for _, p := range projects {
		if p.AppCount+p.DatabaseCount == 0 {
			continue
		}
		if p.Network == store.NetworkShared && p.Note() != nil {
			shared = append(shared, p.Name)
		}
		n := name.ProjectNetworkName(p.ID)
		strict, err := deploy.NetworkIsStrict(ctx, c.Host, n)
		if err != nil {
			continue // not made yet: the first start of a part makes it
		}
		checked++
		if !strict {
			open, networks = append(open, p.Name), append(networks, n)
		}
	}
	switch {
	case len(open) > 0:
		return Result{Name: checkName, Status: Fail,
			Detail: "other projects can reach the parts of " + strings.Join(open, ", ") + ": isolate=strict is missing on " + strings.Join(networks, ", "),
			Fix: fmt.Sprintf("Stop the parts of the project in the panel, run: podman network rm %[1]s && systemctl --user restart %[2]s, then start them again.",
				networks[0], name.NetworkServiceName(networks[0]))}
	case len(shared) > 0:
		return Result{Name: checkName, Status: Warn,
			Detail: "still in the shared network, because a connection to another project was found or the move failed: " + strings.Join(shared, ", "),
			Fix:    "Open the project in the panel: it names the connection and what to do."}
	}
	return Result{Name: checkName, Status: OK, Detail: fmt.Sprintf("%d closed to each other", checked)}
}
