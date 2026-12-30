package envfile

import (
	"regexp"
	"strings"
)

// Entry is one valid KEY=value pair parsed from a .env file or bulk paste.
type Entry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Line  int    `json:"line"`
}

// LineIssue reports a skipped or invalid line using a fixed reason that never echoes secret text.
type LineIssue struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Result holds the parsed entries (duplicate keys resolved last-wins), skipped lines, and invalid lines.
type Result struct {
	Entries []Entry     `json:"entries"`
	Skipped []LineIssue `json:"skipped"`
	Invalid []LineIssue `json:"invalid"`
}

var keyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Parse parses .env text according to the rules shared with ui/src/lib/envfile.ts via testdata/cases.json.
// Error reasons are always fixed strings and never contain line text, keys, or values.
func Parse(input string) Result {
	input = strings.TrimPrefix(input, "\uFEFF")
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")

	lines := strings.Split(input, "\n")
	rawEntries := make([]Entry, 0)
	skipped := make([]LineIssue, 0)
	invalid := make([]LineIssue, 0)

	for i, raw := range lines {
		lineNo := i + 1
		if strings.ContainsRune(raw, 0) {
			invalid = append(invalid, LineIssue{Line: lineNo, Reason: "invalid character in line"})
			continue
		}
		trimmed := strings.TrimLeft(raw, " \t")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "export\t") {
			trimmed = strings.TrimLeft(trimmed[len("export"):], " \t")
		}

		eq := strings.IndexByte(trimmed, '=')
		if eq < 0 {
			invalid = append(invalid, LineIssue{Line: lineNo, Reason: "missing '=' separator"})
			continue
		}

		key := strings.Trim(trimmed[:eq], " \t")
		if !keyRe.MatchString(key) {
			invalid = append(invalid, LineIssue{Line: lineNo, Reason: "invalid key name"})
			continue
		}

		valRaw := trimmed[eq+1:]
		val, reason := parseValue(valRaw)
		if reason != "" {
			invalid = append(invalid, LineIssue{Line: lineNo, Reason: reason})
			continue
		}
		rawEntries = append(rawEntries, Entry{Key: key, Value: val, Line: lineNo})
	}

	// Duplicate keys: last line wins; earlier lines are reported as skipped.
	lastIdx := make(map[string]int, len(rawEntries))
	for idx, e := range rawEntries {
		lastIdx[e.Key] = idx
	}
	entries := make([]Entry, 0, len(lastIdx))
	for idx, e := range rawEntries {
		if lastIdx[e.Key] == idx {
			entries = append(entries, e)
		} else {
			skipped = append(skipped, LineIssue{Line: e.Line, Reason: "duplicate key"})
		}
	}

	return Result{
		Entries: entries,
		Skipped: skipped,
		Invalid: invalid,
	}
}

func parseValue(raw string) (string, string) {
	lead := strings.TrimLeft(raw, " \t")
	if lead == "" {
		return "", ""
	}
	if lead[0] == '"' || lead[0] == '\'' {
		quote := lead[0]
		var b strings.Builder
		closed := false
		rest := ""
		for i := 1; i < len(lead); i++ {
			ch := lead[i]
			if quote == '"' && ch == '\\' && i+1 < len(lead) {
				next := lead[i+1]
				if next == '"' || next == '\\' {
					b.WriteByte(next)
					i++
					continue
				}
			}
			if ch == quote {
				closed = true
				rest = lead[i+1:]
				break
			}
			b.WriteByte(ch)
		}
		if !closed {
			return "", "missing closing quote"
		}
		tail := strings.TrimLeft(rest, " \t")
		if tail != "" && !strings.HasPrefix(tail, "#") {
			return "", "unexpected text after closing quote"
		}
		return b.String(), ""
	}

	// Unquoted: trim spaces/tabs only; space/tab before '#' starts a comment.
	val := raw
	for i := 1; i < len(val); i++ {
		if val[i] == '#' && (val[i-1] == ' ' || val[i-1] == '\t') {
			val = val[:i]
			break
		}
	}
	return strings.Trim(val, " \t"), ""
}
