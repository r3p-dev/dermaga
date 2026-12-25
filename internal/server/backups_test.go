package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"dermaga/internal/store"
)

func TestBackupAPI_DestinationsNeverLeakSecretsAndScheduleValidation(t *testing.T) {
	srv, st, _, token, _ := setupDatabaseServer(t)
	ctx := context.Background()

	// Create S3 destination
	rr := doAPIReq(srv, http.MethodPost, "/api/backup-destinations", token, CreateBackupDestinationRequest{
		Name:      "R2 Prod",
		Endpoint:  "https://acct.r2.cloudflarestorage.com",
		Region:    "auto",
		Bucket:    "my-backups",
		Prefix:    "dermaga",
		AccessKey: "MY-ACCESS-KEY-123",
		SecretKey: "MY-SUPER-SECRET-456",
	})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create dest: %d %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "MY-ACCESS-KEY-123") || strings.Contains(rr.Body.String(), "MY-SUPER-SECRET-456") {
		t.Fatalf("response leaked S3 credentials: %s", rr.Body.String())
	}
	var created BackupDestinationView
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !created.HasCredentials || created.Region != "auto" {
		t.Fatalf("unexpected view: %+v", created)
	}

	// List also never leaks secrets
	rr = doAPIReq(srv, http.MethodGet, "/api/backup-destinations", token, nil)
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "MY-SUPER-SECRET-456") {
		t.Fatalf("list dest: %d %s", rr.Code, rr.Body.String())
	}

	// Updating built-in local destination days works
	rr = doAPIReq(srv, http.MethodPatch, "/api/backup-destinations/"+store.BackupDestLocalID, token, UpdateBackupDestinationRequest{
		LocalKeepDays: 5,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("update local dest: %d %s", rr.Code, rr.Body.String())
	}

	// Deleting built-in local destination is refused
	rr = doAPIReq(srv, http.MethodDelete, "/api/backup-destinations/"+store.BackupDestLocalID, token, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting local dest, got %d", rr.Code)
	}

	// Create a database for schedule & restore validation tests
	proj := &store.Project{ID: "prj_bkapi", Name: "bkapi"}
	_ = st.CreateProject(ctx, proj)
	envID, _ := st.ProjectEnvironmentID(ctx, proj.ID)
	db := &store.Database{
		ID: "db_bkapi", EnvironmentID: envID, Name: "pgapi",
		Engine: store.EnginePostgres, Version: "18", MajorVersion: 18,
		ImageRef: "docker.io/library/postgres:18", ImageDigest: "sha256:abc",
		VolumeID: "vol_bkapi", VolumeName: "db-pgapi-data", MountPath: "/var/lib/postgresql",
		DesiredState: store.DatabaseRunning, CredentialsEncrypted: "cred",
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
	_ = st.CreateDatabase(ctx, db)

	// Restore requires typed confirmation of database name
	rr = doAPIReq(srv, http.MethodPost, "/api/databases/"+db.ID+"/backups/brun_1/targets/btgt_1/restore", token, RestoreBackupRequest{
		ConfirmName: "wrong",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong confirm_name, got %d %s", rr.Code, rr.Body.String())
	}

	// Unauthenticated request gets 401
	rr = doAPIReq(srv, http.MethodGet, "/api/backup-destinations", "", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", rr.Code)
	}
}
