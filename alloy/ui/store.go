package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const settingsSchemaVersion = 2

// Requests remain capped at 1 MiB. Stored settings retain inactive-mode fields
// and credentials, so their complete encoded document has a separate ceiling.
const maxSettingsBytes = 2 << 20

var errSettingsTooLarge = errors.New("saved settings exceed the 2 MiB limit")

type settingsStore interface {
	Load(context.Context) (map[string]any, error)
	LoadSnapshot(context.Context) (map[string]any, error)
	Update(context.Context, func(map[string]any) (map[string]any, error)) error
	Recover(context.Context) error
}

type fileStore struct {
	path       string
	legacyPath string
}

func newFileStore(path, legacyPath string) *fileStore {
	return &fileStore{path: path, legacyPath: legacyPath}
}

func (s *fileStore) Load(ctx context.Context) (map[string]any, error) {
	unlock, err := s.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return s.load(ctx, true)
}

// LoadSnapshot reads a complete settings file (writers use atomic replacement)
// and applies any migration in memory. It does not create or rewrite any files.
func (s *fileStore) LoadSnapshot(ctx context.Context) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.load(ctx, false)
}

// The caller must hold the settings lock when persistMigration is true.
func (s *fileStore) load(ctx context.Context, persistMigration bool) (map[string]any, error) {
	settings, err := readSettings(s.path)
	if err == nil {
		version, valid := settings["schema_version"].(float64)
		if !valid || version != settingsSchemaVersion {
			return nil, fmt.Errorf("read settings: unsupported schema_version %v", settings["schema_version"])
		}
		migrated := migrateSettings(settings)
		if err := validateStoredSettingsTypes(settings); err != nil {
			return nil, err
		}
		if migrated && persistMigration {
			if err := s.saveLocked(ctx, settings); err != nil {
				return nil, fmt.Errorf("persist settings migration: %w", err)
			}
			return readSettings(s.path)
		}
		return settings, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	settings = map[string]any{"schema_version": float64(settingsSchemaVersion)}
	legacy, legacyErr := readSettings(s.legacyPath)
	if legacyErr != nil && !errors.Is(legacyErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read legacy settings: %w", legacyErr)
	}
	if legacyErr == nil {
		for key := range operationalSettingNames {
			if value, present := legacy[key]; present && value != nil {
				settings[key] = value
			}
		}
		if _, present := settings["gcloud_rw_api_key"]; !present {
			if legacySecret, present := legacy["fleet_password"]; present && legacySecret != nil {
				settings["gcloud_rw_api_key"] = legacySecret
			}
		}
	}
	if !persistMigration {
		return settings, nil
	}
	if err := s.saveLocked(ctx, settings); err != nil {
		return nil, fmt.Errorf("persist migrated settings: %w", err)
	}
	return readSettings(s.path)
}

func migrateSettings(settings map[string]any) bool {
	changed := migrateReservedFleetAttribute(settings)
	// Earlier native options and the permissive API could persist nulls.
	// Startup treated those as absent, so preserve that meaning on upgrade
	// rather than forcing otherwise valid settings through recovery.
	for key, value := range settings {
		_, known := operationalSettingNames[key]
		if value == nil && (known || isSecretOption(key) || key == "restart_required") {
			delete(settings, key)
			changed = true
		}
	}
	return migrateStabilityLevelOut(settings) || changed
}

// The stability level became a Native App option. Nothing reads the stored copy
// any more, so leaving it in place would keep showing a value this App no longer
// honors - in the settings file and in every backup that contains it. It is
// dropped rather than migrated; Supervisor owns the value now.
func migrateStabilityLevelOut(settings map[string]any) bool {
	if _, present := settings["alloy_stability_level"]; !present {
		return false
	}
	delete(settings, "alloy_stability_level")
	return true
}

func migrateReservedFleetAttribute(settings map[string]any) bool {
	attributes, ok := settings["fleet_attributes"].(string)
	if !ok || attributes == "" {
		return false
	}
	parts := strings.Split(attributes, ",")
	retained := make([]string, 0, len(parts))
	changed := false
	for _, part := range parts {
		key, _, hasValue := strings.Cut(part, "=")
		if hasValue && reservedFleetAttributeNames[key] {
			changed = true
			continue
		}
		retained = append(retained, part)
	}
	if !changed {
		return false
	}
	if len(retained) == 0 {
		delete(settings, "fleet_attributes")
	} else {
		settings["fleet_attributes"] = strings.Join(retained, ",")
	}
	return true
}

// Update holds the same cross-process lock as initialization across the entire
// read/merge/validate/write transaction. A later request merges the latest
// secrets, rather than silently restoring its earlier snapshot.
func (s *fileStore) Update(ctx context.Context, update func(map[string]any) (map[string]any, error)) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	settings, err := s.load(ctx, true)
	if err != nil {
		return err
	}
	candidate, err := update(settings)
	if err != nil {
		return err
	}
	return s.saveLocked(ctx, candidate)
}

func (s *fileStore) Save(settings map[string]any) error {
	ctx := context.Background()
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.saveLocked(ctx, settings)
}

func (s *fileStore) lock(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o750); err != nil {
		return nil, fmt.Errorf("create settings directory: %w", err)
	}
	lock, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open settings lock: %w", err)
	}
	for {
		if err := ctx.Err(); err != nil {
			_ = lock.Close()
			return nil, err
		}
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); _ = lock.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = lock.Close()
			return nil, fmt.Errorf("lock settings: %w", err)
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = lock.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func encodeSettings(settings map[string]any) ([]byte, error) {
	stored := make(map[string]any, len(settings)+1)
	for key, value := range settings {
		stored[key] = value
	}
	stored["schema_version"] = settingsSchemaVersion
	if err := validateStoredSettingsTypes(stored); err != nil {
		return nil, err
	}
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(stored); err != nil {
		return nil, fmt.Errorf("encode settings: %w", err)
	}
	if data.Len() > maxSettingsBytes {
		return nil, errSettingsTooLarge
	}
	return data.Bytes(), nil
}

func (s *fileStore) saveLocked(ctx context.Context, settings map[string]any) error {
	data, err := encodeSettings(settings)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	temporary, err := os.CreateTemp(dir, "."+filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary settings: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	defer temporary.Close() //nolint:errcheck -- explicit close before replacement reports errors
	if err := temporary.Chmod(0o600); err != nil {
		return fmt.Errorf("protect temporary settings: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync settings: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close settings: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, s.path); err != nil {
		return fmt.Errorf("activate settings: %w", err)
	}
	return syncSettingsDirectory(dir)
}

func syncSettingsDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open settings directory: %w", err)
	}
	defer directory.Close()
	if err := directory.Sync(); err != nil {
		return fmt.Errorf("sync settings directory: %w", err)
	}
	return nil
}

// Recover never decodes damaged data. Archive its exact bytes durably before
// replacing the active file; a failed archive leaves the original untouched.
func (s *fileStore) Recover(ctx context.Context) error {
	unlock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	info, err := os.Lstat(s.path)
	if err != nil {
		return fmt.Errorf("open settings for recovery: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("recovery requires a regular settings file")
	}
	original, err := os.Open(s.path)
	if err != nil {
		return fmt.Errorf("open settings for recovery: %w", err)
	}
	defer original.Close()
	backupDir := filepath.Join(filepath.Dir(s.path), "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return fmt.Errorf("create settings archive directory: %w", err)
	}
	archive, err := os.CreateTemp(backupDir, "settings-"+time.Now().UTC().Format("20060102T150405Z")+"-*.partial")
	if err != nil {
		return fmt.Errorf("create settings archive: %w", err)
	}
	defer archive.Close() //nolint:errcheck -- explicit close reports errors
	if _, err := io.Copy(archive, &contextReader{ctx: ctx, reader: original}); err != nil {
		return fmt.Errorf("archive settings: %w", err)
	}
	if err := archive.Sync(); err != nil {
		return fmt.Errorf("sync settings archive: %w", err)
	}
	if err := archive.Close(); err != nil {
		return fmt.Errorf("close settings archive: %w", err)
	}
	if err := os.Rename(archive.Name(), strings.TrimSuffix(archive.Name(), ".partial")+".json"); err != nil {
		return fmt.Errorf("complete settings archive: %w", err)
	}
	if err := syncSettingsDirectory(backupDir); err != nil {
		return err
	}
	if err := syncSettingsDirectory(filepath.Dir(s.path)); err != nil {
		return err
	}
	return s.saveLocked(ctx, map[string]any{"restart_required": true})
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func readSettings(path string) (map[string]any, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSettingsBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > maxSettingsBytes {
		return nil, errSettingsTooLarge
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var settings map[string]any
	if err := decoder.Decode(&settings); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if settings == nil {
		return nil, fmt.Errorf("decode %s: expected an object", path)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("decode %s: multiple JSON values", path)
		}
		return nil, fmt.Errorf("decode %s: trailing data: %w", path, err)
	}
	return settings, nil
}

var operationalSettingNames = map[string]struct{}{
	"operation_mode": {}, "loki_url": {}, "loki_username": {}, "loki_password": {},
	"logs_system": {}, "logs_homeassistant": {}, "logs_addons": {},
	"logs_exclude_addons": {}, "logs_max_age": {},
	"prometheus_url": {}, "prometheus_username": {}, "prometheus_password": {},
	"instance_name": {}, "metrics_scrape_interval": {}, "host_metrics": {},
	"homeassistant_metrics": {}, "alloy_metrics": {}, "smart_metrics": {}, "process_metrics": {},
	"tempo_url": {}, "tempo_username": {}, "tempo_password": {},
	"traces_enabled": {}, "traces_network_access": {},
	"pyroscope_url": {}, "pyroscope_username": {}, "pyroscope_password": {},
	"alloy_profiling": {}, "fleet_url": {}, "fleet_username": {},
	"gcloud_rw_api_key": {}, "fleet_collector_name": {}, "fleet_attributes": {}, "fleet_default_attributes": {},
	"fleet_poll_frequency": {}, "log_level": {}, "live_debugging": {},
	"alloy_disable_telemetry": {}, "alloy_additional_args": {},
	"additional_config": {}, "manual_config_enabled": {}, "manual_config": {},
}
