package quadlet

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// Limits of a start command (APP-12).
const (
	MaxCommandArgs  = 64
	MaxCommandBytes = 4096
)

// SplitCommand splits a start command typed as one line into arguments like a shell does for
// quoting, and nothing else: no variables, globbing, pipes or other shell syntax (APP-12, SEC-16).
// Single quotes keep everything literally; inside double quotes a backslash escapes only " and \;
// outside quotes it escapes the next character. An empty line means "the image's default" (nil).
func SplitCommand(line string) ([]string, error) {
	if len(line) > MaxCommandBytes {
		return nil, fmt.Errorf("the command is longer than %d bytes", MaxCommandBytes)
	}
	var args []string
	var cur strings.Builder
	inArg, quote := false, rune(0)
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch {
			case r == '"':
				quote = 0
			case r == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\'):
				i++
				cur.WriteRune(runes[i])
			default:
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inArg = r, true
		case r == '\\':
			if i+1 == len(runes) {
				return nil, errors.New("the command ends with a backslash")
			}
			i++
			cur.WriteRune(runes[i])
			inArg = true
		case r == ' ' || r == '\t':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("a %c quote is not closed", quote)
	}
	if inArg {
		args = append(args, cur.String())
	}
	if err := ValidateCommand(args); err != nil {
		return nil, err
	}
	return args, nil
}

// ValidateCommand checks a start command's arguments against APP-12's limits.
func ValidateCommand(args []string) error {
	if len(args) > MaxCommandArgs {
		return fmt.Errorf("the command has more than %d arguments", MaxCommandArgs)
	}
	total := 0
	for _, a := range args {
		total += len(a) + 1
		if a == "" { // Quadlet drops an empty word from Exec=, which would shift the arguments
			return errors.New(`the command has an empty argument ('' or ""), which cannot be passed on`)
		}
		if strings.ContainsFunc(a, unicode.IsControl) {
			return errors.New("the command contains a control character (such as a newline or tab inside quotes)")
		}
	}
	if total > MaxCommandBytes+1 {
		return fmt.Errorf("the command is longer than %d bytes", MaxCommandBytes)
	}
	return nil
}

// execValue renders arguments for Quadlet's Exec=, which splits like systemd: every argument is double
// quoted with " and \ escaped, and systemd's own expansions are turned off ("%%" and "$$").
func execValue(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		a = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(a)
		q[i] = `"` + a + `"`
	}
	return strings.Join(q, " ")
}

// ExecLine renders arguments for a systemd ExecStart= line with the same quoting as Exec= (JOB-2).
func ExecLine(args []string) string { return execValue(args) }
