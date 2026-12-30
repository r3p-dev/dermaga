package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// How far a project is on its way to a network of its own (NET-1).
const (
	NetworkShared  = "shared"  // its parts are in the project's network and in web, old ones with a name (App.WebName)
	NetworkLeaving = "leaving" // they are leaving web now, or were when the daemon stopped
	NetworkOwn     = "own"     // done: only the public apps are in web, without a name
)

// NetworkNote says why a project is still in the shared network, for the panel.
type NetworkNote struct {
	Links  []NetworkLink `json:"links,omitempty"`
	Reason string        `json:"reason,omitempty"` // something went wrong; Links is then empty
}

// NetworkLink is a part of one project that uses a part of another one.
type NetworkLink struct {
	From          string `json:"from"`
	FromProjectID string `json:"from_project_id"`
	FromProject   string `json:"from_project"`
	To            string `json:"to"`
	ToProjectID   string `json:"to_project_id"`
	ToProject     string `json:"to_project"`
	How           string `json:"how"` // "the variable API_URL"
}

// SetProjectNetwork records how far a project is, and why it is not further (nil for nothing to say).
func (s *Store) SetProjectNetwork(ctx context.Context, projectID, state string, note *NetworkNote) error {
	text := ""
	if note != nil {
		b, err := json.Marshal(note)
		if err != nil {
			return err
		}
		text = string(b)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE projects SET network = ?, network_note = ? WHERE id = ?`, state, text, projectID); err != nil {
		return fmt.Errorf("saving the network of a project: %w", err)
	}
	return nil
}

// Note reads NetworkNote, nil when there is none.
func (p Project) Note() *NetworkNote {
	var n NetworkNote
	if p.NetworkNote == "" || json.Unmarshal([]byte(p.NetworkNote), &n) != nil {
		return nil
	}
	return &n
}

// nameInWeb is an ErrNameTaken by a part of another project, because of a name in web.
type nameInWeb string

func (e nameInWeb) Error() string        { return string(e) }
func (e nameInWeb) Is(target error) bool { return target == ErrNameTaken }

// refuseNameInWeb keeps a name in web apart from the names of other projects: an app in web would get the
// address of either part. shown is the name of a part in this project; unit is its own name in web, "" for
// none. A project gives its names in web back when it has its own network.
func refuseNameInWeb(ctx context.Context, q execQuerier, environmentID, shown, unit string) error {
	var mine, other, otherName string
	var theirs bool
	err := q.QueryRowContext(ctx, `SELECT mine.name, p.name, o.shown_name, o.web_name AND p.network != 'own' AND o.unit = ?2
		FROM (SELECT environment_id, shown_name, unit_name AS unit, web_name FROM apps
			UNION ALL SELECT environment_id, shown_name, name, web_name FROM databases) o
		JOIN environments e ON e.id = o.environment_id JOIN projects p ON p.id = e.project_id
		JOIN environments me ON me.id = ?1 JOIN projects mine ON mine.id = me.project_id
		WHERE p.id != mine.id AND ((o.web_name AND p.network != 'own' AND o.unit = ?2)
			OR (?3 != '' AND mine.network != 'own' AND o.shown_name = ?3)) LIMIT 1`, environmentID, shown, unit).Scan(&mine, &other, &otherName, &theirs)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("checking the names in the shared network: %w", err)
	case theirs:
		return nameInWeb(fmt.Sprintf("project %s still uses the name %s for the whole server, until it has its own network. Choose another name, or try again later", other, shown))
	}
	return nameInWeb(fmt.Sprintf("this app still answers to %s on the whole server until project %s has its own network, and project %s has a part with that name. Try again later", otherName, mine, other))
}
