package server

import (
	"fmt"
	"net/http"
	"strconv"
)

const (
	defaultPageLimit = 25
	maxPageLimit     = 100
	maxAllLimit      = 1000
)

type pageParams struct {
	Limit  int
	Offset int
	All    bool
}

// parsePagination parses ?limit=&offset= (UI-9). When allowAll is true, ?all=true returns up to
// maxAllLimit items while handlers still report the true total.
func parsePagination(r *http.Request, allowAll bool) (pageParams, error) {
	q := r.URL.Query()
	if allowAll && q.Get("all") == "true" {
		return pageParams{Limit: maxAllLimit, Offset: 0, All: true}, nil
	}

	p := pageParams{Limit: defaultPageLimit, Offset: 0}
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			return pageParams{}, fmt.Errorf("limit must be an integer")
		}
		if v < 1 {
			return pageParams{}, fmt.Errorf("limit must be at least 1")
		}
		if v > maxPageLimit {
			v = maxPageLimit
		}
		p.Limit = v
	}
	if raw := q.Get("offset"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			return pageParams{}, fmt.Errorf("offset must be an integer")
		}
		if v < 0 {
			return pageParams{}, fmt.Errorf("offset must be 0 or greater")
		}
		p.Offset = v
	}
	return p, nil
}
