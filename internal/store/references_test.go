package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// APP-13, migration 0011: only known target kinds and fields are stored; a referenced database cannot be
// deleted, and the refusal names the app; deleting the referring app removes its references.
func TestEnvReferencesStore_APP13(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if err := st.CreateApp(ctx, &App{ID: "app_shop", Name: "shop", Port: 80, HealthType: "none"}); err != nil {
		t.Fatal(err)
	}
	db := testDatabase("main")
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	app, _ := st.GetApp(ctx, "app_shop")
	for _, bad := range []EnvReference{
		{VarName: "A", TargetKind: "database", TargetID: db.ID, Field: "address"},
		{VarName: "A", TargetKind: "app", TargetID: "app_x", Field: "password"},
		{VarName: "A", TargetKind: "volume", TargetID: "vol_x", Field: "host"},
	} {
		if _, err := st.SaveAppEnvTx(ctx, app.ID, nil, func(rt, bt string, _ []EnvReference) (string, string, []EnvReference, error) {
			return rt, bt, []EnvReference{bad}, nil
		}); err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Errorf("%+v stored: %v", bad, err)
		}
	}
	if _, err := st.SaveAppEnvTx(ctx, app.ID, nil, func(rt, bt string, _ []EnvReference) (string, string, []EnvReference, error) {
		return rt, bt, []EnvReference{{VarName: "DB_HOST", TargetKind: "database", TargetID: db.ID, Field: "host"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if refs, _ := st.ListEnvReferences(ctx, "app_shop"); len(refs) != 1 || refs[0].TargetName != "main" {
		t.Fatalf("references %+v", refs)
	}
	// UpdateAppSettings (settings) keeps the references.
	if err := st.UpdateAppSettings(ctx, app); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDatabase(ctx, db.ID); !errors.Is(err, ErrServiceReferenced) || !strings.Contains(err.Error(), "shop") {
		t.Errorf("delete referenced database: %v", err)
	}
	if err := st.DeleteApp(ctx, "app_shop"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDatabase(ctx, db.ID); err != nil {
		t.Errorf("delete after the referring app is gone: %v", err)
	}
}
