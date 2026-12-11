package services

import (
	"context"

	"catdb/bridge"
	"catdb/internal/storage"
)

const (
	settingsKeyLocale    = "ui.locale"
	settingsKeyTheme     = "ui.theme"
	settingsKeyWorkspace = "ui.workspace"
	// settingsKeyColumnLayoutPrefix names the saved column layout of a table,
	// by its key: ui.layout.<key>.
	settingsKeyColumnLayoutPrefix = "ui.layout."
	// settingsKeyFilterHistoryPrefix names the recent WHERE / ORDER BY pairs
	// of a table, by its key: ui.filters.<key>.
	settingsKeyFilterHistoryPrefix = "ui.filters."
	// settingsKeyTreeDBsPrefix names the databases the object tree shows for
	// a connection; empty means all of them.
	settingsKeyTreeDBsPrefix = "ui.tree.dbs."
)

// themeSystem is the default theme preference: follow the OS appearance.
const themeSystem = "system"

// normalizeTheme maps an arbitrary stored/incoming value onto the three legal
// theme preferences, falling back to "system" for empty or unknown input.
func normalizeTheme(theme string) string {
	switch theme {
	case "light", "dark", themeSystem:
		return theme
	default:
		return themeSystem
	}
}

// SettingsService exposes user preferences (UI locale, theme) to the
// front-end. Values are persisted in the app_settings key/value table.
type SettingsService struct {
	store *storage.Store
}

func NewSettingsService(store *storage.Store) *SettingsService { return &SettingsService{store: store} }
func (s *SettingsService) ServiceName() string                 { return "SettingsService" }

// GetLocale returns the persisted UI locale (e.g. "en-US", "zh-CN"), or ""
// when the user has never chosen one — the front-end then falls back to the
// system locale.
func (s *SettingsService) GetLocale(ctx context.Context) (string, error) {
	return s.store.GetSetting(ctx, settingsKeyLocale)
}

// SetLocale persists the chosen UI locale and rebuilds the native menus
// (app menu + context menus) so they switch language in step with the WebView.
func (s *SettingsService) SetLocale(ctx context.Context, locale string) error {
	if err := s.store.SetSetting(ctx, settingsKeyLocale, locale); err != nil {
		return err
	}
	bridge.SetMenuLocale(locale)
	// Broadcast so every window's WebView switches locale at runtime, even the
	// ones that didn't trigger the change (e.g. the settings child window).
	bridge.Emit("app:locale-changed", map[string]any{"locale": locale})
	return nil
}

// GetTheme returns the persisted theme preference — "light", "dark" or
// "system". Never stored/unknown values normalise to "system".
func (s *SettingsService) GetTheme(ctx context.Context) (string, error) {
	stored, err := s.store.GetSetting(ctx, settingsKeyTheme)
	if err != nil {
		return "", err
	}
	return normalizeTheme(stored), nil
}

// SetTheme persists the chosen theme preference and broadcasts it so every
// window's WebView re-applies its design tokens at runtime.
func (s *SettingsService) SetTheme(ctx context.Context, theme string) error {
	theme = normalizeTheme(theme)
	if err := s.store.SetSetting(ctx, settingsKeyTheme, theme); err != nil {
		return err
	}
	// Flip the app's appearance, which every native window follows.
	bridge.ApplyTheme(theme)
	bridge.Emit("app:theme-changed", map[string]any{"theme": theme})
	return nil
}

// GetWorkspace returns the persisted open-query-tabs snapshot (JSON), or "".
func (s *SettingsService) GetWorkspace(ctx context.Context) (string, error) {
	return s.store.GetSetting(ctx, settingsKeyWorkspace)
}

// SetWorkspace persists the open-query-tabs snapshot (JSON).
func (s *SettingsService) SetWorkspace(ctx context.Context, raw string) error {
	return s.store.SetSetting(ctx, settingsKeyWorkspace, raw)
}

// ColumnLayout returns the column layout (JSON) saved for the table key
// names, "" for a table never arranged.
func (s *SettingsService) ColumnLayout(ctx context.Context, key string) (string, error) {
	return s.store.GetSetting(ctx, settingsKeyColumnLayoutPrefix+key)
}

// SetColumnLayout saves the column layout (JSON) of the table key names.
func (s *SettingsService) SetColumnLayout(ctx context.Context, key, layout string) error {
	return s.store.SetSetting(ctx, settingsKeyColumnLayoutPrefix+key, layout)
}

// FilterHistory returns the recent WHERE / ORDER BY pairs (JSON) of the table
// key names, "" for a table never filtered.
func (s *SettingsService) FilterHistory(ctx context.Context, key string) (string, error) {
	return s.store.GetSetting(ctx, settingsKeyFilterHistoryPrefix+key)
}

// TreeDatabases returns the databases chosen for a connection's object tree
// (JSON array), "" when all are shown.
func (s *SettingsService) TreeDatabases(ctx context.Context, connID string) (string, error) {
	return s.store.GetSetting(ctx, settingsKeyTreeDBsPrefix+connID)
}

// SetTreeDatabases saves the object tree's database filter, "" for all.
func (s *SettingsService) SetTreeDatabases(ctx context.Context, connID, raw string) error {
	return s.store.SetSetting(ctx, settingsKeyTreeDBsPrefix+connID, raw)
}

// SetFilterHistory saves the recent WHERE / ORDER BY pairs (JSON) of the
// table key names; "" forgets them.
func (s *SettingsService) SetFilterHistory(ctx context.Context, key, raw string) error {
	return s.store.SetSetting(ctx, settingsKeyFilterHistoryPrefix+key, raw)
}
