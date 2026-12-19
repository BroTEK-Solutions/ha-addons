package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Exercise the shipped specifications through real HTTP probes. A problem
// entity must be OFF on success, unlike a readiness/running entity.
func TestAlloyProblemSensors(t *testing.T) {
	for _, tc := range []struct {
		name, metric, wantProblem string
		status                    int
	}{
		{"healthy", "alloy_config_last_load_successful 1\n", "OFF", 200},
		{"failed", "alloy_config_last_load_successful 0\n", "ON", 503},
		{"unknown metric", "", "", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/metrics" {
					_, _ = w.Write([]byte(tc.metric))
					return
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			entities, err := specsFor("alloy")
			if err != nil {
				t.Fatal(err)
			}
			for i := range entities {
				if entities[i].Probe.Kind == probeHTTPStatus {
					entities[i].Probe.URL = server.URL + "/health"
				} else {
					entities[i].Probe.URL = server.URL + "/metrics"
				}
			}
			values := newCollector(server.Client()).Collect(context.Background(), entities)
			wantHealth := "OFF"
			wantReady := "ON"
			if tc.status != 200 {
				wantHealth, wantReady = "ON", "OFF"
			}
			if values["healthy"] != wantHealth || values["ready"] != wantReady {
				t.Errorf("health/readiness polarity: got %v", values)
			}
			if tc.wantProblem == "" {
				if values["config_loaded"] != nil {
					t.Errorf("missing metric must remain unknown: %v", values)
				}
			} else if values["config_loaded"] != tc.wantProblem {
				t.Errorf("configuration problem = %v, want %s", values["config_loaded"], tc.wantProblem)
			}
		})
	}
}

func TestDiscoveryReadableModelPreservesIdentity(t *testing.T) {
	info := appInfo{Slug: "repository_alloy", Name: "Grafana Alloy", Version: "1.0.0"}
	encoded, err := buildDiscovery(entitySpec{Key: "ready", Component: componentBinarySensor}, info)
	if err != nil {
		t.Fatal(err)
	}
	var payload discoveryPayload
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Device.Model != "Grafana Alloy" {
		t.Errorf("model = %q, want readable product name", payload.Device.Model)
	}
	if payload.UniqueID != "brotek_repository_alloy_ready" || len(payload.Device.Identifiers) != 1 || payload.Device.Identifiers[0] != "brotek_repository_alloy" {
		t.Errorf("existing registry identity changed: %+v", payload)
	}
}

// Verify smartctl_exporter's active, fault and intentional-idle states.
// Intentional idle (no disks picked) must not raise a problem fault; an active
// or missing mode file with no responding exporter must raise a fault.
func TestSmartctlExporterHealthAndIdle(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mode        string
		writeMode   bool
		serve       bool
		status      int
		body        string
		wantRunning string
		wantHealthy string
		wantVersion any
	}{
		{
			name:        "active healthy",
			mode:        "active\n",
			writeMode:   true,
			serve:       true,
			status:      http.StatusOK,
			body:        `smartctl_exporter_build_info{version="0.15.0"} 1` + "\n",
			wantRunning: "ON",
			wantHealthy: "OFF",
			wantVersion: "0.15.0",
		},
		{
			name:        "active exporter fault",
			mode:        "active\n",
			writeMode:   true,
			serve:       true,
			status:      http.StatusServiceUnavailable,
			wantRunning: "OFF",
			wantHealthy: "ON",
			wantVersion: nil,
		},
		{
			name:        "intentional idle without exporter",
			mode:        "idle\n",
			writeMode:   true,
			serve:       false,
			wantRunning: "OFF",
			wantHealthy: "OFF",
			wantVersion: nil,
		},
		{
			name:        "missing mode file without exporter is a fault",
			writeMode:   false,
			serve:       false,
			wantRunning: "OFF",
			wantHealthy: "ON",
			wantVersion: nil,
		},
		{
			name:        "active mode without exporter is a fault",
			mode:        "active\n",
			writeMode:   true,
			serve:       false,
			wantRunning: "OFF",
			wantHealthy: "ON",
			wantVersion: nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modePath := filepath.Join(t.TempDir(), "mode")
			if tc.writeMode {
				if err := os.WriteFile(modePath, []byte(tc.mode), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("REPORTER_SMARTCTL_MODE_FILE", modePath)

			entities, err := specsFor("smartctl_exporter")
			if err != nil {
				t.Fatal(err)
			}

			var client *http.Client
			var metricsURL string
			if tc.serve {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer server.Close()
				client = server.Client()
				metricsURL = server.URL + "/metrics"
			} else {
				// Start and immediately close a listener so the port refuses connections reliably.
				closed := httptest.NewServer(http.NewServeMux())
				metricsURL = closed.URL + "/metrics"
				client = closed.Client()
				closed.Close()
			}

			for i := range entities {
				entities[i].Probe.URL = metricsURL
			}

			values := newCollector(client).Collect(context.Background(), entities)
			if values["running"] != tc.wantRunning {
				t.Errorf("running = %v, want %s", values["running"], tc.wantRunning)
			}
			if values["healthy"] != tc.wantHealthy {
				t.Errorf("healthy (problem) = %v, want %s", values["healthy"], tc.wantHealthy)
			}
			if values["version"] != tc.wantVersion {
				t.Errorf("version = %v, want %v", values["version"], tc.wantVersion)
			}
		})
	}
}
