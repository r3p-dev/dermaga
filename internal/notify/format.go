package notify

import (
	"encoding/json"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	slackMaxTextChars   = 3500
	discordMaxChars     = 2000
	ntfyMaxMessageBytes = 4096
	telegramMaxChars    = 4096
	genericMaxLogBytes  = 8000
)

// ResolveWebhookFormat determines the webhook payload format. Host matching is exact (never "contains").
func ResolveWebhookFormat(u *url.URL, configured string) string {
	f := strings.ToLower(strings.TrimSpace(configured))
	if f != "" && f != "auto" && ValidWebhookFormats[f] {
		return f
	}
	if u == nil {
		return "generic"
	}
	switch strings.ToLower(u.Hostname()) {
	case "hooks.slack.com":
		return "slack"
	case "discord.com", "discordapp.com":
		return "discord"
	case "ntfy.sh":
		return "ntfy"
	case "api.telegram.org":
		return "telegram"
	default:
		return "generic"
	}
}

// FormattedWebhook holds the target URL (possibly rewritten to server root for ntfy) and JSON body.
type FormattedWebhook struct {
	TargetURL string
	Body      []byte
	Format    string
}

// FormatWebhook builds the target URL and JSON body for the chosen format.
// Logs are shortened when needed; title and link are never cut.
func FormatWebhook(u *url.URL, configuredFormat string, ev Event) (FormattedWebhook, error) {
	format := ResolveWebhookFormat(u, configuredFormat)
	switch format {
	case "slack":
		body, err := formatSlack(ev)
		return FormattedWebhook{TargetURL: u.String(), Body: body, Format: format}, err
	case "discord":
		body, err := formatDiscord(ev)
		return FormattedWebhook{TargetURL: u.String(), Body: body, Format: format}, err
	case "ntfy":
		target, body, err := formatNtfy(u, ev)
		return FormattedWebhook{TargetURL: target, Body: body, Format: format}, err
	case "telegram":
		body, err := formatTelegram(u, ev)
		return FormattedWebhook{TargetURL: u.String(), Body: body, Format: format}, err
	default:
		body, err := formatGeneric(ev)
		return FormattedWebhook{TargetURL: u.String(), Body: body, Format: "generic"}, err
	}
}

func escapeSlackText(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func formatSlack(ev Event) ([]byte, error) {
	header := escapeSlackText(ev.Title)
	if ev.Detail != "" {
		header += "\n" + escapeSlackText(ev.Detail)
	}
	if ev.Href != "" {
		header += "\n" + escapeSlackText(ev.Href)
	}
	logPart := escapeSlackText(ev.LogTail)
	text := joinWithLogLimitChars(header, logPart, slackMaxTextChars, false)
	return json.Marshal(map[string]string{"text": text})
}

func formatHeaderKeepTitleAndLink(title, detail, href string, maxRunes int) string {
	fixed := title
	if href != "" {
		fixed += "\n" + href
	}
	if detail == "" {
		return fixed
	}
	full := title + "\n" + detail
	if href != "" {
		full += "\n" + href
	}
	if utf8.RuneCountInString(full) <= maxRunes {
		return full
	}
	// Reserve room for "\n" before detail; always keep title and link intact.
	avail := maxRunes - utf8.RuneCountInString(fixed) - 1
	if avail <= 0 {
		return fixed
	}
	clipped := truncateRunes(detail, avail)
	if clipped == "" {
		return fixed
	}
	out := title + "\n" + clipped
	if href != "" {
		out += "\n" + href
	}
	return out
}

func formatDiscord(ev Event) ([]byte, error) {
	header := formatHeaderKeepTitleAndLink(ev.Title, ev.Detail, ev.Href, discordMaxChars)
	// Ensure triple backticks inside logs cannot close the Discord code block.
	safeLog := strings.ReplaceAll(ev.LogTail, "```", "``\u200b`")
	content := joinWithLogLimitChars(header, safeLog, discordMaxChars, true)
	return json.Marshal(map[string]any{
		"content": content,
		"allowed_mentions": map[string][]string{
			"parse": {},
		},
	})
}

func formatNtfy(u *url.URL, ev Event) (string, []byte, error) {
	topic := strings.TrimPrefix(u.Path, "/")
	if idx := strings.IndexByte(topic, '/'); idx >= 0 {
		topic = topic[:idx]
	}
	root := *u
	root.Path = "/"
	root.RawPath = ""
	// Keep root.RawQuery intact (may contain ntfy access token).

	header := ev.Detail
	if ev.Href != "" {
		if header != "" {
			header += "\n"
		}
		header += ev.Href
	}
	msg := joinWithLogLimitBytes(header, ev.LogTail, ntfyMaxMessageBytes)

	prio := 3
	tags := []string{"information_source"}
	switch ev.Severity {
	case "error":
		prio = 5
		tags = []string{"rotating_light"}
	case "warning":
		prio = 4
		tags = []string{"warning"}
	}

	body, err := json.Marshal(map[string]any{
		"topic":    topic,
		"title":    ev.Title,
		"message":  msg,
		"priority": prio,
		"tags":     tags,
	})
	return root.String(), body, err
}

func formatTelegram(u *url.URL, ev Event) ([]byte, error) {
	chatID := strings.TrimSpace(u.Query().Get("chat_id"))
	if chatID == "" {
		return nil, ErrTelegramChatIDMissing
	}
	header := formatHeaderKeepTitleAndLink(ev.Title, ev.Detail, ev.Href, telegramMaxChars)
	text := joinWithLogLimitChars(header, ev.LogTail, telegramMaxChars, false)
	// Plain text (no parse_mode) so special chars in commit messages/logs never break Telegram formatting.
	return json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    text,
	})
}

func formatGeneric(ev Event) ([]byte, error) {
	payload := struct {
		Event
		LogTail string `json:"log_tail,omitempty"`
	}{
		Event:   ev,
		LogTail: truncateUTF8Bytes(ev.LogTail, genericMaxLogBytes),
	}
	return json.Marshal(payload)
}

func joinWithLogLimitChars(header, logText string, limit int, codeBlock bool) string {
	if logText == "" {
		return header
	}
	prefix := "\n```\n"
	suffix := "\n```"
	if !codeBlock {
		prefix = "\n"
		suffix = ""
	}
	headerLen := utf8.RuneCountInString(header)
	wrapLen := utf8.RuneCountInString(prefix) + utf8.RuneCountInString(suffix)
	avail := limit - headerLen - wrapLen
	if avail <= 0 {
		return header
	}
	clipped := truncateRunes(logText, avail)
	if clipped == "" {
		return header
	}
	return header + prefix + clipped + suffix
}

func joinWithLogLimitBytes(header, logText string, maxBytes int) string {
	if logText == "" {
		return header
	}
	if len(header) >= maxBytes {
		return truncateUTF8Bytes(header, maxBytes)
	}
	avail := maxBytes - len(header) - 1
	if avail <= 0 {
		return header
	}
	clipped := truncateUTF8Bytes(logText, avail)
	if clipped == "" {
		return header
	}
	return header + "\n" + clipped
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(r[:maxRunes-1]) + "…"
}

// truncateUTF8Bytes truncates s to at most maxBytes without splitting a multi-byte UTF-8 rune.
func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const ellipsis = "…"
	if maxBytes <= len(ellipsis) {
		return ""
	}
	limit := maxBytes - len(ellipsis)
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}
