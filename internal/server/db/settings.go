package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
)

const MaxRetentionDays = int64(3650)

func (db *DB) settingInt(ctx context.Context, key string, fallback int64) (int64, error) {
	setting, err := db.q.GetSetting(ctx, strings.TrimSpace(key))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fallback, nil
		}
		return 0, err
	}
	var value int64
	if err := json.Unmarshal([]byte(setting.ValueJson), &value); err != nil {
		return 0, fmt.Errorf("setting %q must be an integer: %w", key, err)
	}
	return value, nil
}

func (db *DB) setSettingInt(ctx context.Context, key string, value int64) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return db.q.UpsertSetting(ctx, store.UpsertSettingParams{
		Key:       strings.TrimSpace(key),
		ValueJson: string(raw),
	})
}
