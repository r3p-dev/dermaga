package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// How far a project is on its way to a network of its own (NET-1).
const (
	NetworkShared  = "shared"  // its parts are in the project's network and, with their names, in web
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
