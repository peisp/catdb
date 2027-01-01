package services

import (
	"context"
	"path/filepath"
	"testing"

	"catdb/bridge"
	"catdb/internal/storage"
)

func TestUpdateChannelPreference(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "catdb.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	svc := NewSettingsService(store)
	ctx := context.Background()

	// Unset, and the value the Wails build may have left behind.
	if got, err := svc.GetUpdateChannel(ctx); err != nil || got != bridge.UpdateChannelStable {
		t.Fatalf("default channel = %q, %v", got, err)
	}
	if err := store.SetSetting(ctx, settingsKeyUpdateChannel, "beta"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if got, err := svc.GetUpdateChannel(ctx); err != nil || got != bridge.UpdateChannelBeta {
		t.Fatalf("stored channel = %q, %v", got, err)
	}

	if err := svc.SetUpdateChannel(ctx, "nightly"); err != nil {
		t.Fatalf("SetUpdateChannel: %v", err)
	}
	if got, err := svc.GetUpdateChannel(ctx); err != nil || got != bridge.UpdateChannelStable {
		t.Fatalf("normalized channel = %q, %v", got, err)
	}
	if stored, _ := store.GetSetting(ctx, settingsKeyUpdateChannel); stored != bridge.UpdateChannelStable {
		t.Fatalf("persisted channel = %q", stored)
	}
}
