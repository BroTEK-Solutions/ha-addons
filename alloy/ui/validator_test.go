package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAlloyValidatorRendersWithoutWritingSecretsIntoConfig(t *testing.T) {
	dir := t.TempDir()
	alloy := filepath.Join(dir, "alloy")
	script := `#!/usr/bin/env bash
set -eu
config="${@: -1}"
grep -q 'sys.env("LOKI_PASSWORD")' "$config"
! grep -q 'SENTINEL-SECRET' "$config"
`
	if err := os.WriteFile(alloy, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, "")
	settings := map[string]any{
		"operation_mode": "local",
		"loki_url":       "https://logs.example/loki/api/v1/push",
		"loki_username":  "123",
		"loki_password":  "SENTINEL-SECRET",
	}
	if err := validator.Validate(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
}

func TestAlloyValidatorRejectsInvalidManualConfiguration(t *testing.T) {
	dir := t.TempDir()
	alloy := filepath.Join(dir, "alloy")
	script := `#!/usr/bin/env bash
set -eu
config="${@: -1}"
if grep -q INVALID "$config"; then
  echo "manual config is invalid" >&2
  exit 1
fi
`
	if err := os.WriteFile(alloy, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, "")
	err := validator.Validate(context.Background(), map[string]any{
		"operation_mode":        "local",
		"loki_url":              "https://logs.example/loki/api/v1/push",
		"manual_config_enabled": true,
		"manual_config":         "INVALID",
	})
	if err == nil || !strings.Contains(err.Error(), "manual config is invalid") {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestAlloyValidatorValidatesAtOptionsStabilityLevel(t *testing.T) {
	dir := t.TempDir()
	alloy := filepath.Join(dir, "alloy")
	// The fake binary fails unless it is asked to validate at the raised level.
	script := `#!/usr/bin/env bash
set -eu
[ "$2" = "--stability.level=experimental" ] || { echo "wrong stability: $2" >&2; exit 1; }
`
	if err := os.WriteFile(alloy, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	options := filepath.Join(dir, "options.json")
	if err := os.WriteFile(options, []byte(`{"alloy_stability_level":"experimental"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, options)
	if err := validator.Validate(context.Background(), map[string]any{
		"operation_mode": "local",
		"loki_url":       "https://logs.example/loki/api/v1/push",
	}); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

// A stale copy in the settings store must not decide what validation permits,
// and a missing or unreadable options file must fall back to the shipped default
// rather than to an empty flag value Alloy would reject.
func TestAlloyValidatorIgnoresStoredStabilityLevel(t *testing.T) {
	dir := t.TempDir()
	alloy := filepath.Join(dir, "alloy")
	script := `#!/usr/bin/env bash
set -eu
[ "$2" = "--stability.level=generally-available" ] || { echo "wrong stability: $2" >&2; exit 1; }
`
	if err := os.WriteFile(alloy, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, filepath.Join(dir, "absent.json"))
	if err := validator.Validate(context.Background(), map[string]any{
		"operation_mode":        "local",
		"loki_url":              "https://logs.example/loki/api/v1/push",
		"alloy_stability_level": "experimental",
	}); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestAlloyValidatorRejectsStartupOnlyInputs(t *testing.T) {
	tests := []struct {
		name     string
		settings map[string]any
		want     string
	}{
		{
			name: "malformed Fleet attributes",
			settings: map[string]any{
				"operation_mode": "fleet", "fleet_url": "https://fleet.example",
				"fleet_username": "123", "gcloud_rw_api_key": "secret", "fleet_attributes": "foo",
			},
			want: "key=value",
		},
		{
			name: "reserved Fleet targeting attribute",
			settings: map[string]any{
				"operation_mode": "fleet", "fleet_url": "https://fleet.example",
				"fleet_username": "123", "gcloud_rw_api_key": "secret", "fleet_attributes": "ha_addon_instance=other",
			},
			want: "reserved",
		},
		{
			name: "reserved built-in Fleet attribute",
			settings: map[string]any{
				"operation_mode": "fleet", "fleet_url": "https://fleet.example",
				"fleet_username": "123", "gcloud_rw_api_key": "secret", "fleet_attributes": "alloy_legacy_container_name=old",
			},
			want: "reserved",
		},
		{
			name: "invalid additional flag",
			settings: map[string]any{
				"manual_config_enabled": true, "manual_config": "logging {}", "alloy_additional_args": "--bogus",
			},
			want: "unknown flag",
		},
		{
			name: "URL rejected by startup",
			settings: map[string]any{
				"operation_mode": "local", "loki_url": "https://logs.example/has space",
			},
			want: "valid HTTP(S) URL",
		},
		{
			name: "out of range endpoint port",
			settings: map[string]any{
				"operation_mode": "local", "loki_url": "https://logs.example:65536/push",
			},
			want: "valid HTTP(S) URL",
		},
		{
			name: "Unicode endpoint authority rejected like startup",
			settings: map[string]any{
				"operation_mode": "local", "loki_url": "https://éxample.com/push",
			},
			want: "valid HTTP(S) URL",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			alloy := filepath.Join(dir, "alloy")
			script := `#!/usr/bin/env bash
set -eu
if [ "${1:-}" = run ]; then
  case " $* " in *" --bogus "*) echo "unknown flag: --bogus" >&2; exit 1;; esac
  exit 0
fi
exit 0
`
			if err := os.WriteFile(alloy, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, "")
			err := validator.Validate(context.Background(), test.settings)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Validate() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAlloyValidatorRendersSmartMetricsWhenEnabled(t *testing.T) {
	dir := t.TempDir()
	alloy := filepath.Join(dir, "alloy")
	configCopy := filepath.Join(dir, "rendered.alloy")
	script := `#!/usr/bin/env bash
set -eu
cp "${@: -1}" "` + configCopy + `"
`
	if err := os.WriteFile(alloy, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALLOY_CONTAINER_HOSTNAME", "deadbeef-alloy")
	validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, "")
	if err := validator.Validate(context.Background(), map[string]any{
		"operation_mode": "local",
		"prometheus_url": "https://prom.example/api/prom/push",
		"smart_metrics":  true,
	}); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	rendered, err := os.ReadFile(configCopy)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`prometheus.scrape "smartctl"`,
		`"__address__" = "deadbeef-smartctl-exporter:9633"`,
		`job_name        = "integrations/smartctl"`,
	} {
		if !strings.Contains(string(rendered), want) {
			t.Fatalf("rendered candidate missing %q:\n%s", want, rendered)
		}
	}
}

func TestAlloyValidatorRendersLiveDebuggingInFleetAndLocalModes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings map[string]any
	}{
		{
			name: "fleet",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example",
				"fleet_username":    "123",
				"gcloud_rw_api_key": "secret",
				"live_debugging":    true,
			},
		},
		{
			name: "local",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/loki/api/v1/push",
				"live_debugging": true,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			alloy := filepath.Join(dir, "alloy")
			configCopy := filepath.Join(dir, "rendered.alloy")
			script := `#!/usr/bin/env bash
set -eu
cp "${@: -1}" "` + configCopy + `"
`
			if err := os.WriteFile(alloy, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, "")
			if err := validator.Validate(context.Background(), tc.settings); err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
			rendered, err := os.ReadFile(configCopy)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(rendered), "livedebugging {\n  enabled = true\n}") {
				t.Fatalf("rendered candidate missing livedebugging block:\n%s", rendered)
			}
		})
	}
}

func TestValidationErrorsUseFormLabelsPresentInIndexHTML(t *testing.T) {
	indexBytes, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatalf("read static/index.html: %v", err)
	}
	indexHTML := string(indexBytes)

	for key, label := range settingLabels {
		if !strings.Contains(indexHTML, ">"+label+"</label>") && !strings.Contains(indexHTML, "> "+label+"</label>") {
			t.Fatalf("settingLabels[%q] = %q not found verbatim as a <label> in static/index.html", key, label)
		}
	}

	dir := t.TempDir()
	alloy := filepath.Join(dir, "alloy")
	if err := os.WriteFile(alloy, []byte("#!/usr/bin/env bash\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	validator := newAlloyValidator("../rootfs/usr/share/alloy/generate-config.sh", alloy, "")

	cases := []struct {
		name         string
		hostPID      string
		settings     map[string]any
		wantLabels   []string
		forbidTokens []string
	}{
		{
			name: "Loki push endpoint",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/has space",
			},
			wantLabels:   []string{"Loki push endpoint"},
			forbidTokens: []string{"loki_url"},
		},
		{
			name: "Prometheus remote-write endpoint",
			settings: map[string]any{
				"operation_mode": "local",
				"prometheus_url": "https://prom.example/has space",
			},
			wantLabels:   []string{"Prometheus remote-write endpoint"},
			forbidTokens: []string{"prometheus_url"},
		},
		{
			name: "Tempo OTLP HTTP endpoint",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/push",
				"tempo_url":      "https://tempo.example/has space",
			},
			wantLabels:   []string{"Tempo OTLP HTTP endpoint"},
			forbidTokens: []string{"tempo_url"},
		},
		{
			name: "Pyroscope endpoint",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/push",
				"pyroscope_url":  "https://pyro.example/has space",
			},
			wantLabels:   []string{"Pyroscope endpoint"},
			forbidTokens: []string{"pyroscope_url"},
		},
		{
			name: "Fleet Management URL",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example/has space",
				"fleet_username":    "123",
				"gcloud_rw_api_key": "secret",
			},
			wantLabels:   []string{"Fleet Management URL"},
			forbidTokens: []string{"fleet_url"},
		},
		{
			name: "Logs tenant or username",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/push",
				"loki_username":  `bad"user`,
				"loki_password":  "secret",
			},
			wantLabels:   []string{"Logs tenant or username"},
			forbidTokens: []string{"loki_username"},
		},
		{
			name: "Metrics tenant or username",
			settings: map[string]any{
				"operation_mode":      "local",
				"prometheus_url":      "https://prom.example/push",
				"prometheus_username": `bad"user`,
				"prometheus_password": "secret",
			},
			wantLabels:   []string{"Metrics tenant or username"},
			forbidTokens: []string{"prometheus_username"},
		},
		{
			name: "Traces tenant or username",
			settings: map[string]any{
				"operation_mode": "local",
				"tempo_url":      "https://tempo.example/otlp",
				"traces_enabled": true,
				"tempo_username": `bad"user`,
				"tempo_password": "secret",
			},
			wantLabels:   []string{"Traces tenant or username"},
			forbidTokens: []string{"tempo_username"},
		},
		{
			name: "Profiles tenant or username",
			settings: map[string]any{
				"operation_mode":     "local",
				"pyroscope_url":      "https://pyro.example",
				"alloy_profiling":    true,
				"pyroscope_username": `bad"user`,
				"pyroscope_password": "secret",
			},
			wantLabels:   []string{"Profiles tenant or username"},
			forbidTokens: []string{"pyroscope_username"},
		},
		{
			name: "Fleet Management username",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example",
				"fleet_username":    `bad"user`,
				"gcloud_rw_api_key": "secret",
			},
			wantLabels:   []string{"Fleet Management username"},
			forbidTokens: []string{"fleet_username"},
		},
		{
			name: "Collector display name",
			settings: map[string]any{
				"operation_mode":       "fleet",
				"fleet_url":            "https://fleet.example",
				"fleet_username":       "123",
				"gcloud_rw_api_key":    "secret",
				"fleet_collector_name": `bad"collector`,
			},
			wantLabels:   []string{"Collector display name"},
			forbidTokens: []string{"fleet_collector_name"},
		},
		{
			name: "Instance name",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/push",
				"instance_name":  `bad"instance`,
			},
			wantLabels:   []string{"Instance name"},
			forbidTokens: []string{"instance_name"},
		},
		{
			name: "Collector attributes malformed",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example",
				"fleet_username":    "123",
				"gcloud_rw_api_key": "secret",
				"fleet_attributes":  "foo",
			},
			wantLabels:   []string{"Collector attributes"},
			forbidTokens: []string{"fleet_attributes"},
		},
		{
			name: "Collector attributes reserved key",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example",
				"fleet_username":    "123",
				"gcloud_rw_api_key": "secret",
				"fleet_attributes":  "ha_addon_instance=other",
			},
			wantLabels:   []string{"Collector attributes"},
			forbidTokens: []string{"fleet_attributes"},
		},
		{
			name: "Collector attributes quote",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example",
				"fleet_username":    "123",
				"gcloud_rw_api_key": "secret",
				"fleet_attributes":  `env="home"`,
			},
			wantLabels:   []string{"Collector attributes"},
			forbidTokens: []string{"fleet_attributes"},
		},
		{
			name: "missing Fleet Management URL",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_username":    "123",
				"gcloud_rw_api_key": "secret",
			},
			wantLabels: []string{"Fleet Management URL"},
		},
		{
			name: "missing Fleet Management username",
			settings: map[string]any{
				"operation_mode":    "fleet",
				"fleet_url":         "https://fleet.example",
				"gcloud_rw_api_key": "secret",
			},
			wantLabels: []string{"Fleet Management username"},
		},
		{
			name: "missing Grafana Cloud read/write API key",
			settings: map[string]any{
				"operation_mode": "fleet",
				"fleet_url":      "https://fleet.example",
				"fleet_username": "123",
			},
			wantLabels: []string{"Grafana Cloud read/write API key"},
		},
		{
			name: "traces enabled without Tempo OTLP HTTP endpoint",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/push",
				"traces_enabled": true,
			},
			wantLabels: []string{"Receive and forward OTLP traces", "Tempo OTLP HTTP endpoint"},
		},
		{
			name: "profiling enabled without Pyroscope endpoint",
			settings: map[string]any{
				"operation_mode":  "local",
				"loki_url":        "https://logs.example/push",
				"alloy_profiling": true,
			},
			wantLabels: []string{"Profile Alloy itself", "Pyroscope endpoint"},
		},
		{
			name: "Home Assistant metrics without Prometheus remote-write endpoint",
			settings: map[string]any{
				"operation_mode":        "local",
				"loki_url":              "https://logs.example/push",
				"homeassistant_metrics": true,
			},
			wantLabels: []string{"Home Assistant Core metrics", "Prometheus remote-write endpoint"},
		},
		{
			name: "S.M.A.R.T. metrics without Prometheus remote-write endpoint",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/push",
				"smart_metrics":  true,
			},
			wantLabels: []string{"S.M.A.R.T. disk metrics", "Prometheus remote-write endpoint"},
		},
		{
			name:    "Host process metrics without Prometheus remote-write endpoint",
			hostPID: "true",
			settings: map[string]any{
				"operation_mode":  "local",
				"loki_url":        "https://logs.example/push",
				"process_metrics": true,
			},
			wantLabels: []string{"Host process metrics", "Prometheus remote-write endpoint"},
		},
		{
			name: "paired Logs credentials",
			settings: map[string]any{
				"operation_mode": "local",
				"loki_url":       "https://logs.example/push",
				"loki_username":  "123",
			},
			wantLabels: []string{"Logs tenant or username", "Logs token"},
		},
		{
			name: "paired Metrics credentials",
			settings: map[string]any{
				"operation_mode":      "local",
				"prometheus_url":      "https://prom.example/push",
				"prometheus_username": "123",
			},
			wantLabels: []string{"Metrics tenant or username", "Metrics token"},
		},
		{
			name: "paired Traces credentials",
			settings: map[string]any{
				"operation_mode": "local",
				"tempo_url":      "https://tempo.example/otlp",
				"traces_enabled": true,
				"tempo_username": "123",
			},
			wantLabels: []string{"Traces tenant or username", "Traces token"},
		},
		{
			name: "paired Profiles credentials",
			settings: map[string]any{
				"operation_mode":     "local",
				"pyroscope_url":      "https://pyro.example",
				"alloy_profiling":    true,
				"pyroscope_username": "123",
			},
			wantLabels: []string{"Profiles tenant or username", "Profiles token"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ALLOY_HOST_PID", tc.hostPID)
			for _, label := range tc.wantLabels {
				if !strings.Contains(indexHTML, ">"+label+"</label>") && !strings.Contains(indexHTML, "> "+label+"</label>") {
					t.Fatalf("form label %q not found in static/index.html", label)
				}
			}
			err := validator.Validate(context.Background(), tc.settings)
			if err == nil {
				t.Fatalf("Validate() = nil, want error mentioning %v", tc.wantLabels)
			}
			for _, label := range tc.wantLabels {
				if !strings.Contains(err.Error(), label) {
					t.Errorf("Validate() error = %q, want form label %q", err.Error(), label)
				}
			}
			for _, forbid := range tc.forbidTokens {
				if strings.Contains(err.Error(), forbid) {
					t.Errorf("Validate() error = %q, must not expose raw setting key %q", err.Error(), forbid)
				}
			}
		})
	}
}
