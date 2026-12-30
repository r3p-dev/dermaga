package notify

import "time"

// Event is one notification payload passed to formatters and senders.
// It uses the exact field names of the bell API for generic webhooks.
type Event struct {
	ID         string  `json:"id"`
	Event      string  `json:"event"`
	Severity   string  `json:"severity"`
	Title      string  `json:"title"`
	Detail     string  `json:"detail"`
	Href       string  `json:"href,omitempty"`
	AppID      *string `json:"app_id,omitempty"`
	ProjectID  *string `json:"project_id,omitempty"`
	Read       bool    `json:"read"`
	ResolvedAt *string `json:"resolved_at,omitempty"`
	CreatedAt  string  `json:"created_at"`
	// LogTail is optional masked log lines (max 20) for deploy_failed.
	LogTail string `json:"-"`
}

// ChannelSwitches controls per-event delivery to email and webhook.
type ChannelSwitches struct {
	Email   bool `json:"email"`
	Webhook bool `json:"webhook"`
}

// AllChannelEvents lists the 7 events that have email/webhook switches.
var AllChannelEvents = []string{
	"deploy_failed",
	"app_crash",
	"backup_failed",
	"cert_renewal_failing",
	"disk_high",
	"deploy_succeeded",
	"new_device_login",
}

// DefaultSwitches returns the default channel switches (deploy_succeeded is off by default).
func DefaultSwitches() map[string]ChannelSwitches {
	return map[string]ChannelSwitches{
		"deploy_failed":        {Email: true, Webhook: true},
		"app_crash":            {Email: true, Webhook: true},
		"backup_failed":        {Email: true, Webhook: true},
		"cert_renewal_failing": {Email: true, Webhook: true},
		"disk_high":            {Email: true, Webhook: true},
		"deploy_succeeded":     {Email: false, Webhook: false},
		"new_device_login":     {Email: true, Webhook: true},
	}
}

// ValidWebhookFormats lists supported webhook formats.
var ValidWebhookFormats = map[string]bool{
	"auto":     true,
	"slack":    true,
	"discord":  true,
	"ntfy":     true,
	"telegram": true,
	"generic":  true,
}

// Settings holds decrypted credentials for sending (never logged or returned).
type Settings struct {
	SMTPHost      string
	SMTPPort      int
	SMTPUsername  string
	SMTPPassword  string
	SMTPFrom      string
	SMTPTo        string
	WebhookURL    string
	WebhookFormat string
	Events        map[string]ChannelSwitches
}

// HasSMTP reports whether SMTP is configured enough to send email.
func (s Settings) HasSMTP() bool {
	return s.SMTPHost != "" && s.SMTPPort > 0 && s.SMTPFrom != "" && s.SMTPTo != ""
}

// HasWebhook reports whether a webhook URL is configured.
func (s Settings) HasWebhook() bool {
	return s.WebhookURL != ""
}

// Default timeouts & retry limits.
const (
	WebhookTimeout    = 10 * time.Second
	WebhookMaxBody    = 4096
	WebhookMaxRetries = 3
	WebhookMaxBackoff = 30 * time.Second

	SMTPConnectTimeout = 10 * time.Second
	SMTPSendTimeout    = 20 * time.Second
)
