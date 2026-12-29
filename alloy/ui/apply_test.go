package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run init unchanged, substituting just the base image's bashio and Supervisor.
func startupFixture(t *testing.T, settings map[string]any) (*fileStore, string) {
	t.Helper()
	dir := t.TempDir()
	stub := `#!/bin/bash
bashio::log.info() { :; }
bashio::log.warning() { :; }
bashio::log.fatal() { echo "$*" >&2; }
bashio::exit.nok() { exit 1; }
bashio::addons() { echo fixture_slug; }
source "$1"
`
	if err := os.WriteFile(filepath.Join(dir, "bashio"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("CONFIG_DIR", dir)
	t.Setenv("DATA_DIR", dir)
	t.Setenv("SAFE_MODE_OVERRIDE", "false")
	t.Setenv("SAFE_MODE", "false")
	t.Setenv("RESTART_BACKOFF_MARKER", filepath.Join(dir, "backoff"))
	t.Setenv("REPORTER_RESTART_BACKOFF_MARKER", filepath.Join(dir, "reporter-backoff"))
	t.Setenv("GENERATOR", "../rootfs/usr/share/alloy/generate-config.sh")
	t.Setenv("ALLOY_INIT_SCRIPT", "../rootfs/etc/s6-overlay/s6-rc.d/init-alloy/run")
	t.Setenv("OPTIONS_FILE", filepath.Join(dir, "options.json"))
	if err := os.WriteFile(os.Getenv("OPTIONS_FILE"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	store := newFileStore(filepath.Join(dir, "settings.json"), os.Getenv("OPTIONS_FILE"))
	t.Setenv("SETTINGS_FILE", store.path)
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	runStartup(t)
	return store, filepath.Join(dir, "config.alloy")
}

func runStartup(t *testing.T) {
	t.Helper()
	if output, err := exec.CommandContext(t.Context(), "bashio", os.Getenv("ALLOY_INIT_SCRIPT")).CombinedOutput(); err != nil {
		t.Fatalf("init: %v: %s", err, output)
	}
}

func TestPreviewSaved(t *testing.T) {
	for mode, settings := range map[string]map[string]any{
		"local": {"loki_url": "https://logs.example/push", "loki_username": "fixture", "loki_password": "private-fixture"},
		"fleet": {"fleet_url": "https://fleet.example", "fleet_username": "123", "gcloud_rw_api_key": "private-fixture"},
	} {
		t.Run(mode, func(t *testing.T) {
			settings["operation_mode"] = mode
			store, path := startupFixture(t, settings)
			expected, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "fleet" && !bytes.Contains(expected, []byte("fixture_slug")) {
				t.Fatal("missing Supervisor slug")
			}
			settings["manual_config_enabled"] = true
			settings["manual_config"] = "// private manual override"
			settings["restart_required"] = true
			if err := store.Save(settings); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(store.path)
			if err != nil {
				t.Fatal(err)
			}
			handler, err := newAppHandler(store, fakeValidator{}, &fakeSupervisor{}, "http://unused.invalid")
			if err != nil {
				t.Fatal(err)
			}
			preview := func() *httptest.ResponseRecorder {
				resp := httptest.NewRecorder()
				handler.ServeHTTP(resp, httptest.NewRequest("GET", "/api/preview", nil))
				if strings.Contains(resp.Body.String(), "private") {
					t.Fatal("preview exposed private values")
				}
				return resp
			}
			response := preview()
			var data struct {
				Config string `json:"config"`
			}
			if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &data) != nil || data.Config != string(expected) {
				t.Fatalf("preview differs from init: %d %s", response.Code, response.Body)
			}
			if after, err := os.ReadFile(store.path); err != nil || !bytes.Equal(before, after) {
				t.Fatal("preview changed settings")
			}
			if mode == "local" {
				settings["additional_config"] = "// private-fixture"
				if err := store.Save(settings); err != nil {
					t.Fatal(err)
				}
				if resp := preview(); resp.Code != 400 {
					t.Fatalf("expected credential rejection, got %d", resp.Code)
				}
			}
		})
	}
}

func TestApplySaved(t *testing.T) {
	settings := map[string]any{"operation_mode": "local", "loki_url": "https://logs.example/push"}
	store, path := startupFixture(t, settings)
	supervisor := &fakeSupervisor{}
	alloy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/-/reload" {
			t.Errorf("unexpected request %v", r.URL)
		}
		file, err := os.ReadFile(path)
		if err != nil {
			t.Error(err)
		}
		if !bytes.Contains(file, []byte("livedebugging")) {
			http.Error(w, "private diagnostic", 400)
		}
	}))
	defer alloy.Close()
	handler, err := newAppHandler(store, fakeValidator{}, supervisor, alloy.URL)
	if err != nil {
		t.Fatal(err)
	}
	apply := func(debug bool, want int) {
		t.Helper()
		settings["live_debugging"] = debug
		settings["restart_required"] = true
		if err := store.Save(settings); err != nil {
			t.Fatal(err)
		}
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, httptest.NewRequest("POST", "/api/apply", nil))
		if resp.Code != want || strings.Contains(resp.Body.String(), "private diagnostic") || supervisor.restarted {
			t.Fatalf("apply: %d %s restart=%v", resp.Code, resp.Body, supervisor.restarted)
		}
		saved, err := store.Load(context.Background())
		if err != nil || saved["restart_required"] != (want != 200) {
			t.Fatalf("settings: %v %v", saved, err)
		}
	}
	apply(true, 200)
	applied, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runStartup(t)
	if startup, err := os.ReadFile(path); err != nil || !bytes.Equal(startup, applied) {
		t.Fatalf("startup differs: %v", err)
	}
	apply(false, 502)
	if restored, err := os.ReadFile(path); err != nil || !bytes.Equal(restored, applied) {
		t.Fatalf("rollback differs: %v", err)
	}
}

func TestApplyStartupChangeRestarts(t *testing.T) {
	for _, key := range []string{"loki_password", "alloy_additional_args", "alloy_disable_telemetry", "instance_name", "alloy_stability_level", "safe_mode", "missing environment"} {
		t.Run(key, func(t *testing.T) {
			settings := map[string]any{"manual_config_enabled": true, "manual_config": "logging {}"}
			store, _ := startupFixture(t, settings)
			switch key {
			case "safe_mode":
				t.Setenv("SAFE_MODE", "true")
			case "alloy_stability_level":
				if err := os.WriteFile(os.Getenv("OPTIONS_FILE"), []byte(`{"alloy_stability_level":"experimental"}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing environment":
				t.Setenv("ALLOY_INIT_SCRIPT", "missing")
			case "alloy_disable_telemetry":
				settings[key] = false
			default:
				settings[key] = "changed"
			}
			settings["restart_required"] = true
			if err := store.Save(settings); err != nil {
				t.Fatal(err)
			}
			supervisor := &fakeSupervisor{}
			handler, err := newAppHandler(store, fakeValidator{}, supervisor, "http://unused.invalid")
			if err != nil {
				t.Fatal(err)
			}
			resp := httptest.NewRecorder()
			handler.ServeHTTP(resp, httptest.NewRequest("POST", "/api/apply", nil))
			if resp.Code != 202 || !supervisor.restarted {
				t.Fatalf("apply: %d %s", resp.Code, resp.Body)
			}
		})
	}
}

func TestApplyUnreachableAlloyPreservesConfigAndRestarts(t *testing.T) {
	settings := map[string]any{"operation_mode": "local", "loki_url": "https://logs.example/push"}
	store, path := startupFixture(t, settings)
	previous, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate Alloy being down (e.g. during s6 crash-loop restart backoff).
	alloy := httptest.NewServer(http.NotFoundHandler())
	alloy.Close()

	settings["live_debugging"] = true
	settings["restart_required"] = true
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}

	supervisor := &fakeSupervisor{}
	handler, err := newAppHandler(store, fakeValidator{}, supervisor, alloy.URL)
	if err != nil {
		t.Fatal(err)
	}

	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/apply", nil))

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code != http.StatusAccepted || !supervisor.restarted {
		t.Fatalf("apply: %d %s restart=%v rolled_back=%v", resp.Code, resp.Body, supervisor.restarted, bytes.Equal(after, previous))
	}
	if bytes.Equal(after, previous) || !bytes.Contains(after, []byte("livedebugging")) {
		t.Fatalf("config.alloy was not preserved with updated configuration")
	}

	saved, err := store.Load(context.Background())
	if err != nil || saved["restart_required"] != true {
		t.Fatalf("settings after restart fallback: %v %v", saved, err)
	}

	runStartup(t)
	if startup, err := os.ReadFile(path); err != nil || !bytes.Equal(startup, after) {
		t.Fatalf("startup differs from preserved config: %v", err)
	}
}

type reloadTestTransport func(*http.Request) (*http.Response, error)

func (transport reloadTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestApplyCancelledReloadRollsBack(t *testing.T) {
	for _, tc := range []struct {
		name    string
		success bool
	}{
		{name: "connection cancelled"},
		{name: "success raced cancellation", success: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := map[string]any{"operation_mode": "local", "loki_url": "https://logs.example/push"}
			store, path := startupFixture(t, settings)
			previous, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			alloy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/-/reload" {
					t.Errorf("unexpected reload request: %s %s", r.Method, r.URL.Path)
				}
				if tc.success {
					w.WriteHeader(http.StatusOK)
					return
				}
				cancel()
				// Wait until the client closes the connection instead of letting the
				// handler implicitly send a 200 on return.
				<-r.Context().Done()
			}))
			defer alloy.Close()

			settings["live_debugging"] = true
			settings["restart_required"] = true
			if err := store.Save(settings); err != nil {
				t.Fatal(err)
			}

			supervisor := &fakeSupervisor{}
			handler, err := newAppHandler(store, fakeValidator{}, supervisor, alloy.URL)
			if err != nil {
				t.Fatal(err)
			}
			if tc.success {
				// Let the real client transport receive the mock's 200, then cancel
				// before the apply handler can act on it. No scheduling race is needed.
				original := http.DefaultTransport
				http.DefaultTransport = reloadTestTransport(func(r *http.Request) (*http.Response, error) {
					response, err := original.RoundTrip(r)
					if err != nil || response.StatusCode != http.StatusOK {
						t.Errorf("mock reload did not return 200: %v, %v", response, err)
					}
					cancel()
					return response, err
				})
				t.Cleanup(func() { http.DefaultTransport = original })
			}

			resp := httptest.NewRecorder()
			handler.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/apply", nil).WithContext(ctx))
			if resp.Code != http.StatusBadGateway || supervisor.restarted {
				t.Fatalf("apply: %d %s restart=%v", resp.Code, resp.Body, supervisor.restarted)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, previous) {
				t.Fatalf("cancelled reload did not roll back config.alloy: %v", err)
			}
			saved, err := store.Load(t.Context())
			if err != nil || saved["restart_required"] != true {
				t.Fatalf("settings after cancellation: %v %v", saved, err)
			}
		})
	}
}
