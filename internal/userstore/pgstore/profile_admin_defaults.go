package pgstore

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/Silo-Server/silo-server/internal/settingscontract"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// seededAdminDefaultKeys are the settings whose administrator default a new
// profile receives as its own stored profile value (fork-only).
//
// The resolver reports an administrator default with source "default", and
// the server's own subtitle pick (catalog detail, jellycompat) treats that
// source as "nothing chosen". Storing the value on the new profile makes
// every client and server path use it.
var seededAdminDefaultKeys = []string{
	"playback.subtitle_language",
	"playback.subtitle_mode",
	"playback.show_forced_subtitles",
	"playback.subtitle_appearance",
}

// seedProfileAdminDefaults copies the administrator defaults of
// seededAdminDefaultKeys onto a profile created in the same transaction.
// Values a caller writes after CreateProfile replace these. An unset,
// unreadable or invalid default is skipped, so profile creation never fails
// over one.
func seedProfileAdminDefaults(ctx context.Context, exec preferenceSettingsExecutor, userID int, profileID string) error {
	contract, err := settingscontract.Load()
	if err != nil {
		slog.WarnContext(ctx, "skipping administrator defaults for a new profile: settings contract unavailable",
			"component", "pgstore", "error", err)
		return nil
	}
	serverKeys := make([]string, 0, len(seededAdminDefaultKeys))
	for _, key := range seededAdminDefaultKeys {
		serverKeys = append(serverKeys, settingscontract.AdminDefaultSettingKey(key))
	}
	rows, err := exec.Query(ctx, `SELECT key, value FROM server_settings WHERE key = ANY($1)`, serverKeys)
	if err != nil {
		return fmt.Errorf("reading administrator defaults: %w", err)
	}
	defaults := make(map[string]json.RawMessage, len(serverKeys))
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			rows.Close()
			return fmt.Errorf("scanning administrator default: %w", err)
		}
		defaults[key] = json.RawMessage(strings.TrimSpace(value))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading administrator defaults: %w", err)
	}

	for _, key := range seededAdminDefaultKeys {
		raw := defaults[settingscontract.AdminDefaultSettingKey(key)]
		if len(raw) == 0 {
			continue
		}
		def, ok := contract.Lookup(key)
		if !ok {
			continue
		}
		if err := def.ValueSchema.ValidateValue(raw, settingscontract.ObjectSchemas()); err != nil {
			slog.WarnContext(ctx, "skipping an invalid administrator default for a new profile",
				"component", "pgstore", "key", key, "error", err)
			continue
		}
		id := userstore.SettingIdentity{Key: key, Scope: settingscontract.ScopeProfile, ProfileID: profileID}
		// The seed resolves against the same administrator defaults, so the
		// effective value does not change and no owner edit is recorded.
		if _, err := upsertSettingValue(ctx, exec, userID, seededAdminDefaults(defaults), id, raw); err != nil {
			return err
		}
	}
	return nil
}

// seededAdminDefaults serves the administrator defaults already read for a
// seed as settingsresolve.ServerSettings. A missing key reads as unset.
type seededAdminDefaults map[string]json.RawMessage

func (d seededAdminDefaults) Get(_ context.Context, key string) (string, error) {
	return string(d[key]), nil
}
