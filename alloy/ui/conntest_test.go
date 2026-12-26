package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func postConnectionTest(t *testing.T, handler http.Handler, input saveRequest) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/test-connections", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestConnectionAPIReportsClassifiedResultsWithoutSaving(t *testing.T) {
	t.Setenv("SAFE_MODE", "false")
	const stored = "stored-fixture-token"
	submitted := "submitted-fixture-token"
	const upstream = "upstream-fixture-message"
	var logs bytes.Buffer
	previousLog := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousLog) })

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost {
			t.Error("expected a POST probe")
		}
		username, password, hasAuth := r.BasicAuth()
		switch r.URL.Path {
		case "/metrics/push":
			if !hasAuth || username != "metrics-fixture" || password != stored || string(body) != "\x00" || r.Header.Get("Content-Encoding") != "snappy" {
				t.Error("metrics must use stored auth and an empty Snappy block")
			}
			w.WriteHeader(http.StatusOK)
		case "/logs/push":
			if !hasAuth || username != "logs-fixture" || password != submitted || string(body) != "\x00" {
				t.Error("logs must use supplied auth and an empty Snappy block")
			}
			w.WriteHeader(http.StatusUnauthorized)
		case "/profiles/push.v1.PusherService/Push":
			if hasAuth || len(body) != 0 || r.Header.Get("Connect-Protocol-Version") != "1" {
				t.Error("profiles must use an empty Connect request without cleared credentials")
			}
			w.Header().Set("Location", "/must-not-follow")
			w.WriteHeader(http.StatusTemporaryRedirect)
		default:
			t.Errorf("unexpected probe path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, upstream+stored+submitted)
	}))
	defer remote.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	// Reading through the regular Load would persist a migration of this null.
	original := []byte(`{"schema_version":2,"fleet_url":"https://unused.example.invalid","loki_username":"logs-fixture","prometheus_password":"` + stored + `","pyroscope_password":"` + stored + `","manual_config":null}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	store := newFileStore(path, filepath.Join(dir, "options.json"))
	handler, err := newAppHandler(store, fakeValidator{}, &fakeSupervisor{}, remote.URL)
	if err != nil {
		t.Fatal(err)
	}
	clear := ""
	response := postConnectionTest(t, handler, saveRequest{
		Options: map[string]any{
			"operation_mode": "local", "homeassistant_metrics": true, "smart_metrics": true,
			"prometheus_url": remote.URL + "/metrics/push", "prometheus_username": "metrics-fixture",
			"loki_url": remote.URL + "/logs/push", "tempo_url": closed.URL, "pyroscope_url": remote.URL + "/profiles",
		},
		Secrets: map[string]*string{"loki_password": &submitted, "pyroscope_password": &clear},
	})
	var results []connectionTestResult
	want := []connectionTestResult{{"prometheus", "ok"}, {"loki", "bad_credentials"}, {"tempo", "unreachable"}, {"pyroscope", "inconclusive"}}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &results) != nil || !reflect.DeepEqual(results, want) {
		t.Fatalf("connection test = HTTP %d %#v, want %#v", response.Code, results, want)
	}
	for _, marker := range []string{stored, submitted, upstream} {
		if strings.Contains(response.Body.String(), marker) || strings.Contains(logs.String(), marker) {
			t.Fatal("connection test exposed a secret or upstream response body")
		}
	}
	if settings, err := os.ReadFile(path); err != nil || !bytes.Equal(settings, original) {
		t.Fatal("connection test rewrote the settings")
	}
}

func TestConnectionAPIFleetDoesNotRegisterOrUseSavedSecretsInSafeMode(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		username, password, hasAuth := r.BasicAuth()
		if err != nil || r.Method != http.MethodPost || r.URL.Path != "/fleet/collector.v1.CollectorService/GetConfig" || string(body) != "{}" || r.Header.Get("Connect-Protocol-Version") != "1" {
			t.Error("Fleet probe must only call GetConfig with no collector ID or attributes")
		}
		if !hasAuth || username != "fleet-fixture" || password != "legacy-fixture-token" {
			t.Error("Fleet probe did not use the saved legacy credential")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer remote.Close()
	store := &fakeStore{settings: map[string]any{"fleet_password": "legacy-fixture-token", "tempo_url": remote.URL}}
	handler, err := newAppHandler(store, fakeValidator{}, &fakeSupervisor{}, remote.URL)
	if err != nil {
		t.Fatal(err)
	}
	input := saveRequest{Options: map[string]any{"operation_mode": "fleet", "fleet_url": remote.URL + "/fleet", "fleet_username": "fleet-fixture"}}
	t.Setenv("SAFE_MODE", "false")
	result := postConnectionTest(t, handler, input)
	if result.Code != http.StatusOK || strings.TrimSpace(result.Body.String()) != `[{"destination":"fleet","status":"ok"}]` {
		t.Fatalf("Fleet connection test did not succeed (HTTP %d)", result.Code)
	}
	t.Setenv("SAFE_MODE", "true")
	result = postConnectionTest(t, handler, input)
	if result.Code != http.StatusOK || strings.TrimSpace(result.Body.String()) != `[{"destination":"fleet","status":"bad_credentials"}]` {
		t.Fatalf("Safe mode connection test did not reject missing explicit auth (HTTP %d)", result.Code)
	}
	if store.saves != 0 {
		t.Fatal("connection test saved settings")
	}
}
