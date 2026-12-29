package server

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"dermaga/internal/store"
)

// activityCSVLimit bounds "Download as a table": the newest rows that match the filters.
const activityCSVLimit = 10000

// activityText is how the Activity page tells one event. {app}, {db}, {project}, {who}, {pushed}, {size}
// and {variables} are computed, any other {name} is a field of the event's details. A title with a value
// that is not there falls back to the stored description, a note to who did it.
type activityText struct{ icon, title, note string }

// activityTexts is keyed by event, or by event.outcome where the outcome changes the sentence.
var activityTexts = map[string]activityText{
	// versions
	"deploy":                    {"upload", "A new version of {app} started", "{who}"},
	"deploy.image":              {"box", "A new version of {app} started", "{who} chose {image}"},
	"push_deploy":               {"upload", "A new version of {app} started", "{pushed}"},
	"deploy_failed.first":       {"alert", "A new version of {app} failed", "{pushed}"},
	"deploy_failed.kept":        {"alert", "A new version of {app} failed", "{pushed}. The old version stayed online"},
	"deploy_cancel":             {"close", "Stopped a new version of {app} before it was online", "{who}"},
	"rollback":                  {"back", "Went back to an older version of {app}", "{who}"},
	"fresh_copy":                {"upload", "Started a fresh copy of {app}", "{who}"},
	"push_ignored":              {"github", "A push was skipped", "{pushed}. For {app}: {reason}"},
	"image_digest_check":        {"box", "Found a newer version of the program of {app}", "{who}"},
	"recreate_self_heal_failed": {"alert", "{app} could not be put back after a stop of the server", "{who}"},
	"route_sync_failed":         {"alert", "The addresses of {app} could not be updated", "{who}"},
	"restart":                   {"back", "Restarted {app}", "{who}"},
	"restart.failed":            {"alert", "Restarting {app} failed", "{who}"},
	"app_create":                {"plus", "Added {app}", "{who}"},
	"app_delete":                {"trash", "Deleted {name}", "{who}"},
	"app_moved":                 {"folder", "Moved {name} to {to_project}", "{who}"},
	"app_move_undone":           {"alert", "Moved {name} back to {from_project}", "The copy in {to_project} did not come online"},
	"app_stop":                  {"close", "Stopped {app}", "{who}"},
	"app_start":                 {"check", "Started {app} again", "{who}"},
	"app_rename":                {"pencil", "Changed the name {old_name} to {new_name}", "{who}"},
	"app_rename_undone":         {"alert", "Put the name {name} back", "The copy named {tried_name} did not come online"},
	"app_settings_update":       {"sliders", "Changed the settings of {app}", "{who}"},
	"app_network_update":        {"globe", "Changed who can open {app}", "{who}"},
	"env_change":                {"pencil", "Changed {variables}", "{who}"},
	"env_change.db":             {"pencil", "Changed the variables of {db}", "{who}"},
	"project_env_change":        {"pencil", "Changed the shared variables of {project}", "{who}"},
	"secret_copy":               {"copy", "Copied {what} of {subject}", "{who}"},
	"secret_reveal":             {"copy", "Looked at a hidden value of {subject}", "{who}"},
	"headers_update":            {"sliders", "Changed the browser rules of {app}", "{who}"},
	"middleware_update":         {"sliders", "Changed the visitor rules of {app}", "{who}"},
	"volume_attach":             {"folder", "Added a folder that {app} keeps", "{who}"},
	"volume_detach":             {"folder", "Took a kept folder away from {app}", "{who}"},
	"volume_create":             {"folder", "Made a new kept folder", "{who}"},
	"volume_delete":             {"trash", "Deleted a kept folder", "{who}"},
	"volume_update":             {"pencil", "Changed what a kept folder holds", "{who}"},
	"volume_download.started":   {"download", "Started a download of the files of {app}", "{who}"},
	"volume_download.completed": {"download", "Downloaded the files of {app}", "{who}, {size}"},
	"volume_download":           {"alert", "A download of the files of {app} stopped halfway", "{who}"},
	"upload.started":            {"upload", "Started sending {file_name}", "{who}"},
	"upload.succeeded":          {"upload", "Put the files of {file_name} in place", "{who}"},
	"upload.cancelled":          {"close", "Stopped sending {file_name}", "{who}"},
	"upload.failed":             {"alert", "The files of {file_name} could not be put in place", "{who}"},
	"job_create":                {"clock", "Added the task {job}", "{who}"},
	"job_update":                {"clock", "Changed the task {job}", "{who}"},
	"job_delete":                {"trash", "Deleted the task {job}", "{who}"},
	"job_run":                   {"clock", "Ran the task {job} now", "{who}"},
	"job_skipped":               {"clock", "The task {job} was skipped", "{who}"},
	"job_failed":                {"alert", "The task {job} failed", "{who}"},
	"domains_update":            {"globe", "Changed the addresses of {app}", "{who}"},
	"domain_dns_verified":       {"globe", "{domain} points to this server now", "{who}"},
	"domain_cert_failed":        {"alert", "The secure connection could not be made", "{who}, for {domain}"},
	"cert_created":              {"lock", "The secure connection is ready", "{who}, for {domain}"},
	"cert_renewed":              {"lock", "The secure connection was renewed", "{who}, for {domain}"},

	// projects
	"project_created":       {"folder", "Added the project {name}", "{who}"},
	"project_updated":       {"pencil", "Changed the project {name}", "{who}"},
	"project_deleted":       {"trash", "Deleted the project {name}", "{who}"},
	"project_network":       {"lock", "Gave {name} its own network", "Other projects can no longer reach it"},
	"project_network_check": {"lock", "Checked again whether {name} can have its own network", "{who}"},

	// databases
	"database_create.completed":          {"database", "Added {db}", "{who}"},
	"database_create.failed":             {"alert", "Starting {db} for the first time failed", "{who}"},
	"database_create":                    {"database", "Started making {db}", "{who}"},
	"database_start.completed":           {"check", "Started {db}", "{who}"},
	"database_start.failed":              {"alert", "Starting {db} failed", "{who}"},
	"database_stop.completed":            {"close", "Stopped {db}", "{who}"},
	"database_stop.failed":               {"alert", "Stopping {db} failed", "{who}"},
	"database_restart.completed":         {"back", "Restarted {db}", "{who}"},
	"database_restart.failed":            {"alert", "Restarting {db} failed", "{who}"},
	"database_delete":                    {"trash", "Deleted {name}", "{who}"},
	"database_delete.failed":             {"alert", "Deleting {db} failed", "{who}"},
	"database_link":                      {"database", "Connected {app} to {db}", "{who}"},
	"database_unlink":                    {"database", "Disconnected {app} from {db}", "{who}"},
	"database_password.completed":        {"lock", "Changed the password of {db}", "{who}"},
	"database_password.failed":           {"alert", "Changing the password of {db} failed", "The old password still works"},
	"database_password.undone":           {"lock", "Put the old password of {db} back", "The change was interrupted"},
	"database_local_access":              {"sliders", "Changed how {db} can be reached from outside", "{who}"},
	"database_settings_update.completed": {"sliders", "Changed the settings of {db}", "{who}"},
	"database_settings_update.failed":    {"alert", "Changing the settings of {db} failed", "It runs with the old settings"},
	"database_image_update.completed":    {"box", "Updated the program of {db}", "{who}"},
	"database_image_update.failed":       {"alert", "Updating the program of {db} failed", "{who}"},
	"db_dump.started":                    {"download", "Started a download of a copy of the data", "{who}"},
	"db_dump.completed":                  {"download", "Downloaded a copy of the data", "{who}, {size}"},
	"db_dump.aborted":                    {"alert", "A download of a copy of the data stopped halfway", "{who}"},
	"db_raw_files.completed":             {"download", "Downloaded the raw files", "{who}, {size}"},
	"db_raw_files.failed":                {"alert", "A download of the raw files stopped halfway", "{who}"},
	"db_pre_restore_download":            {"download", "Downloaded the copy made before a restore", "{who}"},
	"db_restore.started":                 {"back", "Started putting data into {db}", "{who}"},
	"db_restore.succeeded":               {"back", "Put data into {db}", "{who}"},
	"db_restore.failed":                  {"alert", "Putting data into {db} failed", "{who}"},
	"db_restore.cancelled":               {"close", "Stopped putting data into {db}", "{who}"},
	"backup_schedule":                    {"clock", "Changed when backups of {db} are made", "{who}"},
	"backup_succeeded":                   {"check", "Made a backup of {db}", "{who}, {size}"},
	"backup_failed":                      {"alert", "A backup of {db} failed", "{who}"},
	"backup_destination_create":          {"server", "Added a place for backups", "{who}"},
	"backup_destination_update":          {"server", "Changed a place for backups", "{who}"},
	"backup_destination_delete":          {"trash", "Removed a place for backups", "{who}"},

	// signing in
	"login":                   {"user", "Signed in", "{who}"},
	"login_failed":            {"alert", "Someone could not sign in", "Wrong password or code"},
	"logout":                  {"sign-out", "Signed out", "{who}"},
	"password_changed":        {"lock", "Changed the password of the panel", "All other devices were signed out"},
	"reauth_failed":           {"alert", "Typed a wrong password or code in Settings", "{who}"},
	"totp_enabled":            {"phone", "Turned on the code from your phone", "{who}"},
	"admin_totp_disable":      {"phone", "Turned off the code from your phone", "{who}"},
	"admin_set_password":      {"lock", "Set the password from the server", "All devices were signed out"},
	"session_revoked":         {"computer", "Signed out a device", "{who}"},
	"sessions_revoked_others": {"computer", "Signed out all other devices", "{who}"},
	"login_unblocked":         {"lock", "Unblocked all addresses at sign-in", "{who}"},

	// GitHub
	"github_connect":                  {"github", "Connected GitHub", "{who}"},
	"github_disconnect":               {"github", "Disconnected GitHub", "{who}"},
	"github_webhook_moved":            {"github", "GitHub now sends its news to the new address", "{who}"},
	"github_repos_removed":            {"github", "GitHub took away access to some projects", "{who}"},
	"github_installation_deleted":     {"alert", "dermaga was removed on GitHub", "{who}"},
	"github_installation_suspended":   {"alert", "dermaga was paused on GitHub", "{who}"},
	"github_installation_unsuspended": {"github", "dermaga works again on GitHub", "{who}"},
	"hook_domain_removed":             {"globe", "Removed the separate address for GitHub", "{who}"},

	// server and settings
	"daemon_start":                 {"server", "dermaga started", "{who}"},
	"cleanup":                      {"server", "Removed old app versions", "{who}, {freed} freed"},
	"cleanup.full":                 {"server", "Removed old app versions", "{who}. The server was {used_percent}% full"},
	"traefik_restart":              {"globe", "Restarted the web entrance", "{who}"},
	"traefik_restart.failed":       {"alert", "Restarting the web entrance failed", "{who}"},
	"checks_update":                {"sliders", "Changed the automatic checks", "{who}"},
	"defaults_update":              {"sliders", "Changed what new apps start with", "{who}"},
	"defaults_sync_failed":         {"alert", "The new browser rules could not be used yet", "{who}"},
	"panel_domain_set":             {"globe", "Changed the address of the panel", "{who}"},
	"panel_route_sync_failed":      {"alert", "The address of the panel could not be updated", "{who}"},
	"notification_settings_update": {"bell", "Changed the alerts", "{who}"},
	"notification_delivery_failed": {"alert", "An alert could not be sent", "{who}"},
	"update_started":               {"download", "Started the update of dermaga to {to}", "{who}"},
	"update_updated":               {"check", "dermaga was updated from {from} to {to}", "{who}"},
	"update_rolled_back":           {"back", "dermaga went back from {from} to {to}", "{who}"},
	"update_restored":              {"alert", "The update to {to} failed", "dermaga {from} is back"},
	"update_restore_failed":        {"alert", "The update to {to} failed", "{from} could not be put back"},
	"update_refused":               {"alert", "The update to {to} was refused", "{who}"},
	"update_failed":                {"alert", "The update to {to} failed", "{who}"},
}

var activityField = regexp.MustCompile(`\{([a-z_]+)\}`)

// activityEntry turns a stored event into what the page and the file show. Actor and details stay on the
// server: a failed sign-in is stored with the address it came from.
func activityEntry(l store.AuditLog) AuditLogEntry {
	details := map[string]any{}
	_ = json.Unmarshal(l.Details, &details)
	outcome, _ := details["outcome"].(string)
	switch {
	case l.Event == "deploy" && details["image"] != nil:
		outcome = "image"
	case l.Event == "env_change" && l.DatabaseID != "":
		outcome = "db"
	}
	text, ok := activityTexts[l.Event+"."+outcome]
	if !ok {
		text = activityTexts[l.Event]
	}

	who := map[string]string{"you": "You", "github": "GitHub", "dermaga": "dermaga itself"}[l.Who]
	if who == "" {
		who = "Someone"
	}
	if by, _ := details["pushed_by"].(string); by != "" {
		who = by
	}
	field := func(name string) string {
		switch name {
		case "who":
			return who
		case "app":
			return l.AppName
		case "db":
			return l.DatabaseName
		case "project":
			return l.ProjectName
		case "subject":
			for _, s := range []string{l.AppName, l.DatabaseName, l.ProjectName} {
				if s != "" {
					return s
				}
			}
			return ""
		case "pushed":
			if msg, _ := details["message"].(string); msg != "" && l.Who == "github" {
				return who + " pushed “" + firstLine(msg) + "”"
			}
			return who
		case "variables":
			if names := stringList(details["variables"]); len(names) == 1 {
				return "the variable " + names[0]
			} else if len(names) > 1 {
				return fmt.Sprintf("%d variables", len(names))
			}
			if l.AppName != "" {
				return "the variables of " + l.AppName
			}
			return ""
		case "size":
			return byteWords(details["bytes"])
		case "freed":
			return byteWords(details["freed_bytes"])
		}
		switch v := details[name].(type) {
		case string:
			return v
		case float64:
			return fmt.Sprintf("%.0f", v)
		}
		return ""
	}
	fill := func(tmpl, fallback string) string {
		missing := false
		out := activityField.ReplaceAllStringFunc(tmpl, func(m string) string {
			v := field(m[1 : len(m)-1])
			missing = missing || v == ""
			return v
		})
		if tmpl == "" || missing {
			return fallback
		}
		return out
	}

	e := AuditLogEntry{ID: l.ID, Event: l.Event, Icon: text.icon, Who: l.Who, AppID: l.AppID, CreatedAt: l.CreatedAt,
		Title: fill(text.title, l.Description), Note: fill(text.note, who)}
	if e.Icon == "" {
		e.Icon = "activity"
	}
	if l.DatabaseID != "" {
		e.DatabaseID = &l.DatabaseID
	}
	switch {
	case l.AppName != "":
		e.Where = l.AppName + " in " + l.ProjectName
	case l.DatabaseName != "":
		e.Where = l.DatabaseName + " in " + l.ProjectName
	case l.ProjectName != "":
		e.Where = l.ProjectName
	default:
		e.Where = "Server"
	}
	return e
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

func stringList(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func byteWords(v any) string {
	n, ok := v.(float64)
	if !ok {
		return ""
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n, i = n/1024, i+1
	}
	if i > 0 && n < 10 {
		return fmt.Sprintf("%.1f %s", n, units[i])
	}
	return fmt.Sprintf("%.0f %s", n, units[i])
}

// shortImage names an image as people do, without the registry and the owner: meilisearch:v1.15.
func shortImage(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	return path.Base(ref)
}

// changedVariables lists the names whose value or place changed, never a value.
func changedVariables(curRT, nextRT, curBT, nextBT map[string]string, curRefs, nextRefs []store.EnvReference) []string {
	names := map[string]bool{}
	diff := func(a, b map[string]string) {
		for k, v := range a {
			if other, ok := b[k]; !ok || other != v {
				names[k] = true
			}
		}
	}
	refs := func(list []store.EnvReference) map[string]string {
		m := make(map[string]string, len(list))
		for _, r := range list {
			m[r.VarName] = r.TargetKind + " " + r.TargetID + " " + r.Field
		}
		return m
	}
	diff(curRT, nextRT)
	diff(nextRT, curRT)
	diff(curBT, nextBT)
	diff(nextBT, curBT)
	diff(refs(curRefs), refs(nextRefs))
	diff(refs(nextRefs), refs(curRefs))
	return slices.Sorted(maps.Keys(names))
}

// activityFilter reads the filters that the page and the file share.
func activityFilter(r *http.Request) (store.AuditFilter, error) {
	q := r.URL.Query()
	f := store.AuditFilter{Origin: q.Get("origin"), Who: q.Get("who"), ProjectID: q.Get("project_id"), Search: strings.TrimSpace(q.Get("q"))}
	if f.Who != "" && f.Who != "you" && f.Who != "github" && f.Who != "dermaga" {
		return f, fmt.Errorf("who must be you, github or dermaga")
	}
	if len(f.Search) > 200 {
		return f, fmt.Errorf("the search text is too long")
	}
	if appID := q.Get("app_id"); appID != "" {
		f.AppID = &appID
	}
	for name, dst := range map[string]**time.Time{"since": &f.Since, "until": &f.Until} {
		if v := q.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return f, fmt.Errorf("%s must be a time such as 2026-12-23T16:02:00Z", name)
			}
			*dst = &t
		}
	}
	if f.Search != "" {
		f.SearchEvents = eventsSaying(f.Search)
	}
	return f, nil
}

// eventsSaying finds the events whose own words, without the names in them, hold the text.
func eventsSaying(text string) []string {
	text = strings.ToLower(text)
	found := map[string]bool{}
	for key, t := range activityTexts {
		if strings.Contains(strings.ToLower(activityField.ReplaceAllString(t.title, "\x00")), text) {
			event, _, _ := strings.Cut(key, ".")
			found[event] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// handleAuditLogs lists what happened, filtered and counted in SQL (AUD-2).
func (s *Server) handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	filter, err := activityFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	filter.Limit, filter.Offset = page.Limit, page.Offset
	logs, err := s.cfg.Store.ListAuditLogs(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load the activity")
		return
	}
	total, err := s.cfg.Store.CountAuditLogs(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count the activity")
		return
	}
	entries := make([]AuditLogEntry, 0, len(logs))
	for _, l := range logs {
		entries = append(entries, activityEntry(l))
	}
	writeJSON(w, http.StatusOK, AuditLogsResponse{Logs: entries, Total: total, Limit: filter.Limit, Offset: filter.Offset, FileLimit: activityCSVLimit})
}

// handleAuditLogsFile gives the filtered rows as CSV, newest first, at most activityCSVLimit.
func (s *Server) handleAuditLogsFile(w http.ResponseWriter, r *http.Request) {
	filter, err := activityFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	filter.Limit = activityCSVLimit
	logs, err := s.cfg.Store.ListAuditLogs(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load the activity")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="dermaga-activity-`+s.now().UTC().Format("20060102")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	out := csv.NewWriter(w)
	_ = out.Write([]string{"When (UTC)", "What happened", "Who and more", "Where"})
	for _, l := range logs {
		e := activityEntry(l)
		_ = out.Write([]string{csvCell(e.CreatedAt), csvCell(e.Title), csvCell(e.Note), csvCell(e.Where)})
	}
	out.Flush()
}

// csvCell keeps a spreadsheet from running a cell as a formula: commit messages and names come from others.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
