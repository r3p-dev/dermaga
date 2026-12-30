package deploy

// DeployEvent carries metadata for deploy_failed and deploy_succeeded notifications.
// LogTail contains at most 20 lines already masked with app and project secrets.
type DeployEvent struct {
	AppID         string
	AppName       string
	ProjectID     string
	DeploymentID  string
	ReleaseNumber int
	Reason        string
	LogTail       string
}

// BackupEvent carries metadata for backup_failed and backup_succeeded notifications.
// It intentionally excludes raw error strings that may contain URLs with credentials.
type BackupEvent struct {
	DatabaseID   string
	DatabaseName string
	ProjectID    string
	RunID        string
	Trigger      string
}

// EventSink receives lifecycle events from deploy and backup operations.
// Implementations must never block or fail the caller.
type EventSink interface {
	OnDeployFailed(ev DeployEvent)
	OnDeploySucceeded(ev DeployEvent)
	OnBackupFailed(ev BackupEvent)
	OnBackupSucceeded(ev BackupEvent)
}
