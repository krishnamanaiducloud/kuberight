package postgres

import (
	"context"
	"testing"
)

func TestPortalConcurrentStartupAndLegacyRead(t *testing.T) {
	ctx := context.Background()
	store, e := Open(ctx, testDatabase(t), Options{})
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	ch := make(chan error, 4)
	for range 4 {
		go func() { ch <- MigratePortal(ctx, store.Pool()) }()
	}
	for range 4 {
		if err := <-ch; err != nil {
			t.Fatal(err)
		}
	}
	if err := VerifySchema(ctx, store.Pool()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool().Exec(ctx, "select 1 from kr_signins,kr_sessions,kr_identity_audit limit 0"); err != nil {
		t.Fatal(err)
	}
}
