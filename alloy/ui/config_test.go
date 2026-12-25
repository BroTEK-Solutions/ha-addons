package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestProjectConfigInfersModesWithoutExposingSecrets(t *testing.T) {
	tests := []struct {
		name       string
		options    map[string]any
		wantMode   string
		wantLegacy bool
	}{
		{"fleet", map[string]any{"fleet_url": "https://fleet.example", "gcloud_rw_api_key": "fleet-secret"}, "fleet", false},
		{"local", map[string]any{"loki_url": "https://logs.example", "loki_password": "logs-secret"}, "local", false},
		{"legacy hybrid", map[string]any{"fleet_url": "https://fleet.example", "prometheus_url": "https://metrics.example"}, "legacy-hybrid", true},
		{"explicit selection wins", map[string]any{"operation_mode": "local", "fleet_url": "https://fleet.example"}, "local", false},
		{"invalid explicit selection is inferred but not configured", map[string]any{"operation_mode": "hybrid", "fleet_url": "https://fleet.example"}, "fleet", false},
		{"legacy Fleet password is shown as shared key configured", map[string]any{"fleet_url": "https://fleet.example", "fleet_password": "old-secret"}, "fleet", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := projectConfig(test.options)
			if got.Mode != test.wantMode || got.LegacyHybrid != test.wantLegacy {
				t.Fatalf("mode = %q legacy=%v, want %q legacy=%v", got.Mode, got.LegacyHybrid, test.wantMode, test.wantLegacy)
			}
			for _, key := range secretOptionNames {
				if _, exposed := got.Options[key]; exposed {
					t.Fatalf("secret %q was exposed in options", key)
				}
			}
			if _, encoded := got.Options["gcloud_rw_api_key"]; encoded {
				t.Fatal("Fleet key value reached the browser projection")
			}
			if test.name == "legacy Fleet password is shown as shared key configured" && !got.Secrets["gcloud_rw_api_key"] {
				t.Fatal("legacy Fleet password was not projected as a configured shared key")
			}
			wantConfigured := test.name == "explicit selection wins"
			if got.ModeConfigured != wantConfigured {
				t.Fatalf("mode_configured = %v, want %v", got.ModeConfigured, wantConfigured)
			}
		})
	}
}

func TestProjectConfigExposesRestartRequirementOutsideOptions(t *testing.T) {
	got := projectConfig(map[string]any{"operation_mode": "fleet", "restart_required": true})
	if !got.RestartRequired {
		t.Fatal("restart requirement was not projected")
	}
	if _, exposed := got.Options["restart_required"]; exposed {
		t.Fatal("internal restart marker reached editable options")
	}
}

func TestMergeOptionsPreservesOmittedSecretsAndAppliesExplicitUpdates(t *testing.T) {
	current := map[string]any{
		"operation_mode":      "local",
		"loki_password":       "keep-me",
		"prometheus_password": "replace-me",
		"tempo_password":      "clear-me",
	}
	submitted := map[string]any{"operation_mode": "fleet", "fleet_url": "https://fleet.example"}
	replacement := "new-value"
	clear := ""

	got := mergeOptions(current, submitted, map[string]*string{
		"prometheus_password": &replacement,
		"tempo_password":      &clear,
	})
	want := map[string]any{
		"operation_mode":      "fleet",
		"fleet_url":           "https://fleet.example",
		"loki_password":       "keep-me",
		"prometheus_password": "new-value",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged options = %#v, want %#v", got, want)
	}
}

func TestMergeOptionsRemovesLegacyFleetAliasWhenSharedKeyChanges(t *testing.T) {
	for name, value := range map[string]string{
		"clear":   "",
		"replace": "new-shared-key",
	} {
		t.Run(name, func(t *testing.T) {
			current := map[string]any{
				"operation_mode": "fleet",
				"fleet_password": "legacy-key",
			}
			submitted := map[string]any{"operation_mode": "fleet"}
			update := value

			got := mergeOptions(current, submitted, map[string]*string{
				"gcloud_rw_api_key": &update,
			})

			if _, present := got["fleet_password"]; present {
				t.Fatalf("legacy Fleet alias survived %s: %#v", name, got)
			}
			if value == "" {
				if _, present := got["gcloud_rw_api_key"]; present {
					t.Fatalf("cleared shared key survived: %#v", got)
				}
			} else if got["gcloud_rw_api_key"] != value {
				t.Fatalf("replacement shared key = %#v, want %q", got["gcloud_rw_api_key"], value)
			}
		})
	}
}

func TestMergeOptionsPreservesInactiveModeConfiguration(t *testing.T) {
	current := map[string]any{
		"operation_mode":       "fleet",
		"fleet_url":            "https://fleet.example",
		"fleet_username":       "123",
		"fleet_poll_frequency": "5m",
		"gcloud_rw_api_key":    "fleet-secret",
		"loki_url":             "https://old-logs.example",
	}
	submitted := map[string]any{
		"operation_mode": "local",
		"loki_url":       "https://new-logs.example",
	}

	got := mergeOptions(current, submitted, map[string]*string{})
	for key, want := range map[string]any{
		"operation_mode":       "local",
		"loki_url":             "https://new-logs.example",
		"fleet_url":            "https://fleet.example",
		"fleet_username":       "123",
		"fleet_poll_frequency": "5m",
		"gcloud_rw_api_key":    "fleet-secret",
	} {
		if got[key] != want {
			t.Errorf("merged %s = %#v, want %#v", key, got[key], want)
		}
	}
}

func TestValidateModeRequirementsRejectsInvalidLocalCrossFieldOptions(t *testing.T) {
	tests := []struct {
		name    string
		options map[string]any
		want    string
	}{
		{
			"traces without Tempo",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "traces_enabled": true},
			"Tempo OTLP HTTP endpoint",
		},
		{
			"profiling without Pyroscope",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "alloy_profiling": true},
			"Pyroscope endpoint",
		},
		{
			"Home Assistant metrics without Prometheus",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "homeassistant_metrics": true},
			"Prometheus remote-write endpoint",
		},
		{
			"S.M.A.R.T. metrics without Prometheus",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "smart_metrics": true},
			"Prometheus remote-write endpoint",
		},
		{
			"Loki username without password",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "loki_username": "123"},
			"Logs tenant or username and Logs token",
		},
		{
			"Prometheus username without password",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "prometheus_username": "123"},
			"Metrics tenant or username and Metrics token",
		},
		{
			"Tempo username without password",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "tempo_username": "123"},
			"Traces tenant or username and Traces token",
		},
		{
			"Pyroscope username without password",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "pyroscope_username": "123"},
			"Profiles tenant or username and Profiles token",
		},
		{
			"password without username",
			map[string]any{"operation_mode": "local", "loki_url": "https://logs.example", "loki_password": "secret"},
			"Logs tenant or username and Logs token",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateModeRequirements(test.options)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validateModeRequirements() error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func TestValidateModeRequirementsAllowsCompleteManualOverrideWithoutDestinations(t *testing.T) {
	err := validateModeRequirements(map[string]any{
		"manual_config_enabled": true,
		"manual_config":         "logging {}",
	})
	if err != nil {
		t.Fatalf("manual override rejected: %v", err)
	}
}

func TestSmartMetricsIsABooleanSetting(t *testing.T) {
	if err := validateSettingType("smart_metrics", true); err != nil {
		t.Fatalf("smart_metrics=true rejected: %v", err)
	}
	if err := validateSettingType("smart_metrics", "true"); err == nil {
		t.Fatal("smart_metrics accepted a string")
	}
}

func TestLiveDebuggingIsABooleanSettingAndWorksInFleetAndLocal(t *testing.T) {
	if err := validateSettingType("live_debugging", true); err != nil {
		t.Fatalf("live_debugging=true rejected: %v", err)
	}
	if err := validateSettingType("live_debugging", false); err != nil {
		t.Fatalf("live_debugging=false rejected: %v", err)
	}
	if err := validateSettingType("live_debugging", "true"); err == nil {
		t.Fatal("live_debugging accepted a string")
	}
	if err := validateModeRequirements(map[string]any{
		"operation_mode":    "fleet",
		"fleet_url":         "https://fleet.example",
		"fleet_username":    "123",
		"gcloud_rw_api_key": "secret",
		"live_debugging":    true,
	}); err != nil {
		t.Fatalf("Fleet mode with live_debugging=true rejected: %v", err)
	}
	if err := validateModeRequirements(map[string]any{
		"operation_mode": "local",
		"prometheus_url": "https://prom.example/api/prom/push",
		"host_metrics":   false,
		"alloy_metrics":  false,
		"live_debugging": true,
	}); err == nil {
		t.Fatal("live_debugging alone must not satisfy Local active telemetry requirement")
	}
}

func TestValidateModeRequirementsLocalActiveTelemetry(t *testing.T) {
	tests := []struct {
		name           string
		hostPID        string
		options        map[string]any
		wantErr        bool
		wantSubstrings []string
		omitSubstrings []string
	}{
		{
			name: "Prometheus URL with all metric switches off and blank additional_config is rejected",
			options: map[string]any{
				"operation_mode":        "local",
				"prometheus_url":        "https://prom.example/api/prom/push",
				"host_metrics":          false,
				"homeassistant_metrics": false,
				"alloy_metrics":         false,
				"smart_metrics":         false,
				"process_metrics":       false,
				"additional_config":     "",
			},
			wantErr: true,
			wantSubstrings: []string{
				"Host metrics",
				"Home Assistant Core metrics",
				"Alloy self-monitoring metrics",
				"S.M.A.R.T. disk metrics",
			},
			omitSubstrings: []string{"Host process metrics"},
		},
		{
			name: "Prometheus URL with only process_metrics on without host visibility is rejected",
			options: map[string]any{
				"operation_mode":  "local",
				"prometheus_url":  "https://prom.example/api/prom/push",
				"host_metrics":    false,
				"alloy_metrics":   false,
				"process_metrics": true,
			},
			wantErr:        true,
			wantSubstrings: []string{"Host metrics", "Alloy self-monitoring metrics"},
			omitSubstrings: []string{"Host process metrics"},
		},
		{
			name:    "Prometheus URL with only process_metrics on with host visibility saves",
			hostPID: "true",
			options: map[string]any{
				"operation_mode":  "local",
				"prometheus_url":  "https://prom.example/api/prom/push",
				"host_metrics":    false,
				"alloy_metrics":   false,
				"process_metrics": true,
			},
		},
		{
			name:    "Prometheus URL with all metric switches off with host visibility names Host process metrics too",
			hostPID: "true",
			options: map[string]any{
				"operation_mode":  "local",
				"prometheus_url":  "https://prom.example/api/prom/push",
				"host_metrics":    false,
				"alloy_metrics":   false,
				"process_metrics": false,
			},
			wantErr: true,
			wantSubstrings: []string{
				"Host metrics",
				"Home Assistant Core metrics",
				"Alloy self-monitoring metrics",
				"S.M.A.R.T. disk metrics",
				"Host process metrics",
			},
		},
		{
			name: "Tempo URL with traces off and whitespace-only additional_config is rejected",
			options: map[string]any{
				"operation_mode":    "local",
				"tempo_url":         "https://tempo.example/otlp",
				"traces_enabled":    false,
				"additional_config": "  \n\t ",
			},
			wantErr:        true,
			wantSubstrings: []string{"Receive and forward OTLP traces"},
		},
		{
			name: "Pyroscope URL with profiling off is rejected",
			options: map[string]any{
				"operation_mode":  "local",
				"pyroscope_url":   "https://pyroscope.example",
				"alloy_profiling": false,
			},
			wantErr:        true,
			wantSubstrings: []string{"Profile Alloy itself"},
		},
		{
			name: "Multiple inactive URLs list switches for each configured destination",
			options: map[string]any{
				"operation_mode":  "local",
				"prometheus_url":  "https://prom.example/api/prom/push",
				"host_metrics":    false,
				"alloy_metrics":   false,
				"tempo_url":       "https://tempo.example/otlp",
				"traces_enabled":  false,
				"pyroscope_url":   "https://pyroscope.example",
				"alloy_profiling": false,
			},
			wantErr: true,
			wantSubstrings: []string{
				"Host metrics",
				"Receive and forward OTLP traces",
				"Profile Alloy itself",
			},
		},
		{
			name: "Loki URL saves even with all log switches off",
			options: map[string]any{
				"operation_mode":     "local",
				"loki_url":           "https://logs.example/loki/api/v1/push",
				"logs_system":        false,
				"logs_homeassistant": false,
				"logs_addons":        false,
			},
		},
		{
			name: "Prometheus URL with missing host_metrics and alloy_metrics counts them as on",
			options: map[string]any{
				"operation_mode": "local",
				"prometheus_url": "https://prom.example/api/prom/push",
			},
		},
		{
			name: "Prometheus URL with host_metrics off and missing alloy_metrics counts alloy_metrics as on",
			options: map[string]any{
				"operation_mode": "local",
				"prometheus_url": "https://prom.example/api/prom/push",
				"host_metrics":   false,
			},
		},
		{
			name: "Prometheus URL with alloy_metrics off and missing host_metrics counts host_metrics as on",
			options: map[string]any{
				"operation_mode": "local",
				"prometheus_url": "https://prom.example/api/prom/push",
				"alloy_metrics":  false,
			},
		},
		{
			name: "Prometheus URL with only homeassistant_metrics on saves",
			options: map[string]any{
				"operation_mode":        "local",
				"prometheus_url":        "https://prom.example/api/prom/push",
				"host_metrics":          false,
				"alloy_metrics":         false,
				"homeassistant_metrics": true,
			},
		},
		{
			name: "Prometheus URL with only smart_metrics on saves",
			options: map[string]any{
				"operation_mode": "local",
				"prometheus_url": "https://prom.example/api/prom/push",
				"host_metrics":   false,
				"alloy_metrics":  false,
				"smart_metrics":  true,
			},
		},
		{
			name: "Tempo URL with traces on saves",
			options: map[string]any{
				"operation_mode": "local",
				"tempo_url":      "https://tempo.example/otlp",
				"traces_enabled": true,
			},
		},
		{
			name: "Pyroscope URL with profiling on saves",
			options: map[string]any{
				"operation_mode":  "local",
				"pyroscope_url":   "https://pyroscope.example",
				"alloy_profiling": true,
			},
		},
		{
			name: "Inactive Tempo URL beside active Loki URL saves",
			options: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/loki/api/v1/push",
				"tempo_url":      "https://tempo.example/otlp",
				"traces_enabled": false,
			},
		},
		{
			name: "Inactive Prometheus URL beside active Tempo URL saves",
			options: map[string]any{
				"operation_mode": "local",
				"prometheus_url": "https://prom.example/api/prom/push",
				"host_metrics":   false,
				"alloy_metrics":  false,
				"tempo_url":      "https://tempo.example/otlp",
				"traces_enabled": true,
			},
		},
		{
			name: "Inactive Tempo URL with non-blank additional_config saves",
			options: map[string]any{
				"operation_mode":    "local",
				"tempo_url":         "https://tempo.example/otlp",
				"traces_enabled":    false,
				"additional_config": "logging {}",
			},
		},
		{
			name: "Inactive Prometheus URL with non-blank additional_config saves",
			options: map[string]any{
				"operation_mode":    "local",
				"prometheus_url":    "https://prom.example/api/prom/push",
				"host_metrics":      false,
				"alloy_metrics":     false,
				"additional_config": `prometheus.scrape "custom" {}`,
			},
		},
		{
			name: "No destination URLs even with non-blank additional_config is rejected",
			options: map[string]any{
				"operation_mode":    "local",
				"additional_config": "logging {}",
			},
			wantErr:        true,
			wantSubstrings: []string{"destination"},
		},
		{
			name: "Fleet mode without local signals is unchanged",
			options: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example",
				"fleet_username":    "123",
				"gcloud_rw_api_key": "secret",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("ALLOY_HOST_PID", test.hostPID)
			err := validateModeRequirements(test.options)
			if !test.wantErr {
				if err != nil {
					t.Fatalf("validateModeRequirements() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validateModeRequirements() = nil, want error containing %v", test.wantSubstrings)
			}
			for _, want := range test.wantSubstrings {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("validateModeRequirements() error = %q, want substring %q", err.Error(), want)
				}
			}
			for _, omit := range test.omitSubstrings {
				if strings.Contains(err.Error(), omit) {
					t.Errorf("validateModeRequirements() error = %q, did not expect %q", err.Error(), omit)
				}
			}
		})
	}
}

func TestConfigAPIRejectsLocalSaveWithNoActiveTelemetry(t *testing.T) {
	tests := []struct {
		name           string
		initial        map[string]any
		body           string
		wantStatus     int
		wantSubstrings []string
	}{
		{
			name: "Tempo URL with traces off returns HTTP 400 naming the switch",
			initial: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://old-logs.example/push",
			},
			body:           `{"options":{"operation_mode":"local","loki_url":"","tempo_url":"https://tempo.example/otlp","traces_enabled":false},"secrets":{}}`,
			wantStatus:     http.StatusBadRequest,
			wantSubstrings: []string{"Receive and forward OTLP traces"},
		},
		{
			name:       "Prometheus URL with all metric switches off returns HTTP 400 naming switches",
			initial:    map[string]any{},
			body:       `{"options":{"operation_mode":"local","prometheus_url":"https://prom.example/api/prom/push","host_metrics":false,"homeassistant_metrics":false,"alloy_metrics":false,"smart_metrics":false},"secrets":{}}`,
			wantStatus: http.StatusBadRequest,
			wantSubstrings: []string{
				"Host metrics",
				"Alloy self-monitoring metrics",
			},
		},
		{
			name:       "Inactive URL with non-blank additional_config saves with HTTP 200",
			initial:    map[string]any{},
			body:       `{"options":{"operation_mode":"local","tempo_url":"https://tempo.example/otlp","traces_enabled":false,"additional_config":"logging {}"},"secrets":{}}`,
			wantStatus: http.StatusOK,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("ALLOY_HOST_PID", "")
			store := &fakeStore{settings: test.initial}
			handler, err := newAppHandler(store, fakeValidator{}, &fakeSupervisor{}, "http://127.0.0.1:12345")
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/config", bytes.NewBufferString(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("POST /api/config status = %d, want %d; body = %s", response.Code, test.wantStatus, response.Body.String())
			}
			var payload apiResponse
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode response: %v (body=%s)", err, response.Body.String())
			}
			if test.wantStatus == http.StatusBadRequest {
				if payload.OK {
					t.Fatalf("expected ok=false in 400 response: %s", response.Body.String())
				}
				if store.saves != 0 {
					t.Fatalf("store.saves = %d, want 0", store.saves)
				}
				for _, want := range test.wantSubstrings {
					if !strings.Contains(payload.Message, want) {
						t.Errorf("response message = %q, want substring %q", payload.Message, want)
					}
				}
			} else if !payload.OK || store.saves != 1 {
				t.Fatalf("expected ok=true and saves=1, got ok=%v saves=%d body=%s", payload.OK, store.saves, response.Body.String())
			}
		})
	}
}
