package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func optionsFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "options.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOptionsNeverDecodeToken(t *testing.T) {
	opts, err := loadOptions(optionsFile(t, `{"api_token":"SENTINEL","api_server_address":"example.com:443","future":true}`))
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(opts)
	if strings.Contains(string(encoded), "SENTINEL") {
		t.Fatal("API token reached browser-facing type")
	}
}

func TestSummarizeMetricsAllowlistsTypesAndDropsSensitiveLabels(t *testing.T) {
	metrics := `sm_agent_api_connection_status 1
sm_agent_info{id="probe-secret",name="private-name",version="0.63.0"} 1
sm_agent_updater_scrapers_total{type="http",tenantId="42"} 2
sm_agent_scraper_operations_total{type="http",tenantId="42"} 12
sm_agent_scraper_errors_total{type="http",source="private-target"} 1
sm_agent_updater_scrapers_total{type="future-secret-type"} 9
sm_agent_publisher_push_total{tenantID="42",type="metrics"} 8
process_start_time_seconds 100`
	samples, err := parseMetrics(strings.NewReader(metrics))
	if err != nil {
		t.Fatal(err)
	}
	got := summarizeMetrics(samples, time.Unix(160, 0))
	encoded, _ := json.Marshal(got)
	for _, secret := range []string{"probe-secret", "private-name", "private-target", "tenantId", "future-secret-type"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("sensitive value %q escaped allowlist: %s", secret, encoded)
		}
	}
	if (got.Connected == nil || !*got.Connected) || got.AgentVersion != "0.63.0" || (got.ProcessUptime == nil || *got.ProcessUptime != 60) || (got.Pushes == nil || *got.Pushes != 8) {
		t.Fatalf("unexpected diagnostics: %+v", got)
	}
	if len(got.Checks) != 1 || got.Checks[0].Type != "HTTP" || (got.Checks[0].Running == nil || *got.Checks[0].Running != 2) || (got.Checks[0].Executions == nil || *got.Checks[0].Executions != 12) || (got.Checks[0].Errors == nil || *got.Checks[0].Errors != 1) {
		t.Fatalf("unexpected check summary: %+v", got.Checks)
	}
}

func TestCollectStatusCombinesMetricsAndReachability(t *testing.T) {
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("sm_agent_api_connection_status 1\n"))
	}))
	defer agent.Close()
	dial := func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("connection refused") }
	got := collectStatus(context.Background(), optionsFile(t, `{"api_token":"secret","api_server_address":"example.com:443"}`), agent.URL, true, agent.Client(), dial, func() time.Time { return time.Unix(0, 0) })
	if !got.AgentResponding || (got.Diagnostics.Connected == nil || !*got.Diagnostics.Connected) || !got.BrowserChecks || got.Endpoint.Reachable {
		t.Fatalf("unexpected status: %+v", got)
	}
}

func TestIngressOnlyRejectsDirectAccess(t *testing.T) {
	handler := ingressOnly("172.30.32.2", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "192.168.1.2:1"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("direct access returned %d", recorder.Code)
	}
}

func TestStatusHandlerHasSecurityHeaders(t *testing.T) {
	handler := newHandler(optionsFile(t, `{}`), "http://127.0.0.1:1", false)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("page response missing security policy: %d", recorder.Code)
	}
}

func TestStatusPageIdentifiesVariant(t *testing.T) {
	for _, tc := range []struct {
		name    string
		browser bool
		label   string
	}{
		{"standard", false, "Synthetic Monitoring probe"},
		{"browser", true, "Synthetic Monitoring browser probe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHandler(optionsFile(t, `{}`), "http://127.0.0.1:1", tc.browser)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d", recorder.Code)
			}
			body := recorder.Body.String()
			if !strings.Contains(body, "<h1>"+tc.label+"</h1>") {
				t.Errorf("status page heading missing %q", tc.label)
			}
			if !strings.Contains(body, "<title>"+tc.label+" status</title>") {
				t.Errorf("status page title missing %q", tc.label+" status")
			}
		})
	}
}

func TestStatusPageHTMLSemanticsAndLiveRegion(t *testing.T) {
	handler := newHandler(optionsFile(t, `{}`), "http://127.0.0.1:1", false)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `<html lang="en">`) {
		t.Errorf("status page must declare <html lang=\"en\">")
	}
	for _, col := range []string{"Type", "Running", "Executions", "Errors"} {
		want := `<th scope="col">` + col + `</th>`
		if !strings.Contains(body, want) {
			t.Errorf("missing column header with scope=\"col\": %s", want)
		}
	}
	statusTags := regexp.MustCompile(`<([a-z]+)\b[^>]*\brole="status"[^>]*>([^<]*)</[a-z]+>`).FindAllStringSubmatch(body, -1)
	if len(statusTags) != 1 {
		t.Fatalf("expected exactly 1 role=\"status\" element, got %d", len(statusTags))
	}
	if strings.Contains(statusTags[0][0], "hidden") {
		t.Errorf("role=\"status\" element must not carry hidden attribute: %s", statusTags[0][0])
	}
	if statusTags[0][2] != "" {
		t.Errorf("role=\"status\" element must be empty in initial HTML, got %q", statusTags[0][2])
	}
}

func TestMetricsMissingAndTruncatedRemainUnknown(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		truncated  bool
	}{
		{"empty", "", false}, {"partial", "sm_agent_publisher_push_total 0\n", false},
		{"truncated", "sm_agent_api_connection_status 1\n", true},
		{"invalid", "sm_agent_api_connection_status broken\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.truncated {
					w.Header().Set("Content-Length", "1000")
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer upstream.Close()
			handler := newHandler(optionsFile(t, `{}`), upstream.URL, false)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/status", nil))
			var payload map[string]any
			if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			d := payload["diagnostics"].(map[string]any)
			if d["connected"] != nil {
				t.Fatalf("missing/failed metric became observation: %s", recorder.Body.String())
			}
			if tc.name == "partial" {
				if d["pushes"] != float64(0) {
					t.Fatalf("observed zero lost: %v", d)
				}
			} else if d["pushes"] != nil {
				t.Fatalf("unobserved counter not unknown: %v", d)
			}
			if (tc.truncated || tc.name == "invalid") && payload["agent_responding"] != false {
				t.Fatal("invalid metrics read reported successful")
			}
		})
	}
}

func ptrFloat64(v float64) *float64 {
	return &v
}

func TestStatusHandlerCheckTypes(t *testing.T) {
	cases := []struct {
		rawType     string
		wantDisplay string
		wantPresent bool
		running     float64
		executions  float64
		errors      float64
	}{
		{rawType: "browser", wantDisplay: "Browser", wantPresent: true, running: 1, executions: 10, errors: 0},
		{rawType: "dns", wantDisplay: "DNS", wantPresent: true, running: 2, executions: 20, errors: 1},
		{rawType: "grpc", wantDisplay: "gRPC", wantPresent: true, running: 3, executions: 30, errors: 2},
		{rawType: "http", wantDisplay: "HTTP", wantPresent: true, running: 4, executions: 40, errors: 3},
		{rawType: "multihttp", wantDisplay: "MultiHTTP", wantPresent: true, running: 5, executions: 50, errors: 4},
		{rawType: "ping", wantDisplay: "Ping", wantPresent: true, running: 6, executions: 60, errors: 5},
		{rawType: "scripted", wantDisplay: "Scripted", wantPresent: true, running: 7, executions: 70, errors: 6},
		{rawType: "tcp", wantDisplay: "TCP", wantPresent: true, running: 8, executions: 80, errors: 7},
		{rawType: "traceroute", wantDisplay: "Traceroute", wantPresent: true, running: 9, executions: 90, errors: 8},
		{rawType: "k6", wantPresent: false, running: 1, executions: 1, errors: 1},
		{rawType: "unknown", wantPresent: false, running: 1, executions: 1, errors: 1},
	}

	for _, tc := range cases {
		t.Run(tc.rawType, func(t *testing.T) {
			metrics := fmt.Sprintf(
				"sm_agent_api_connection_status 1\n"+
					"sm_agent_updater_scrapers_total{type=%q} %g\n"+
					"sm_agent_scraper_operations_total{type=%q} %g\n"+
					"sm_agent_scraper_errors_total{type=%q} %g\n",
				tc.rawType, tc.running,
				tc.rawType, tc.executions,
				tc.rawType, tc.errors,
			)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(metrics))
			}))
			defer upstream.Close()

			handler := newHandler(optionsFile(t, `{}`), upstream.URL, false)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/status", nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
			}

			var got statusResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}

			var want []checkMetrics
			if tc.wantPresent {
				want = []checkMetrics{{
					Type:       tc.wantDisplay,
					Running:    ptrFloat64(tc.running),
					Executions: ptrFloat64(tc.executions),
					Errors:     ptrFloat64(tc.errors),
				}}
			} else {
				want = []checkMetrics{}
			}
			if !reflect.DeepEqual(got.Diagnostics.Checks, want) {
				t.Fatalf("checks for %q = %+v, want %+v", tc.rawType, got.Diagnostics.Checks, want)
			}
		})
	}
}

func TestStatusHandlerNineCheckTypesFixture(t *testing.T) {
	metrics := `sm_agent_api_connection_status 1
sm_agent_info{version="0.73.0"} 1
sm_agent_updater_scrapers_total{type="browser"} 1
sm_agent_scraper_operations_total{type="browser"} 11
sm_agent_scraper_errors_total{type="browser"} 0
sm_agent_updater_scrapers_total{type="dns"} 2
sm_agent_scraper_operations_total{type="dns"} 22
sm_agent_scraper_errors_total{type="dns"} 1
sm_agent_updater_scrapers_total{type="grpc"} 3
sm_agent_scraper_operations_total{type="grpc"} 33
sm_agent_scraper_errors_total{type="grpc"} 2
sm_agent_updater_scrapers_total{type="http"} 4
sm_agent_scraper_operations_total{type="http"} 44
sm_agent_scraper_errors_total{type="http"} 3
sm_agent_updater_scrapers_total{type="multihttp"} 5
sm_agent_scraper_operations_total{type="multihttp"} 55
sm_agent_scraper_errors_total{type="multihttp"} 4
sm_agent_updater_scrapers_total{type="ping"} 6
sm_agent_scraper_operations_total{type="ping"} 66
sm_agent_scraper_errors_total{type="ping"} 5
sm_agent_updater_scrapers_total{type="scripted"} 7
sm_agent_scraper_operations_total{type="scripted"} 77
sm_agent_scraper_errors_total{type="scripted"} 6
sm_agent_updater_scrapers_total{type="tcp"} 8
sm_agent_scraper_operations_total{type="tcp"} 88
sm_agent_scraper_errors_total{type="tcp"} 7
sm_agent_updater_scrapers_total{type="traceroute"} 9
sm_agent_scraper_operations_total{type="traceroute"} 99
sm_agent_scraper_errors_total{type="traceroute"} 8
`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(metrics))
	}))
	defer upstream.Close()

	handler := newHandler(optionsFile(t, `{}`), upstream.URL, true)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
	}

	t.Logf("/api/status JSON: %s", strings.TrimSpace(recorder.Body.String()))

	var got statusResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	want := []checkMetrics{
		{Type: "Browser", Running: ptrFloat64(1), Executions: ptrFloat64(11), Errors: ptrFloat64(0)},
		{Type: "DNS", Running: ptrFloat64(2), Executions: ptrFloat64(22), Errors: ptrFloat64(1)},
		{Type: "gRPC", Running: ptrFloat64(3), Executions: ptrFloat64(33), Errors: ptrFloat64(2)},
		{Type: "HTTP", Running: ptrFloat64(4), Executions: ptrFloat64(44), Errors: ptrFloat64(3)},
		{Type: "MultiHTTP", Running: ptrFloat64(5), Executions: ptrFloat64(55), Errors: ptrFloat64(4)},
		{Type: "Ping", Running: ptrFloat64(6), Executions: ptrFloat64(66), Errors: ptrFloat64(5)},
		{Type: "Scripted", Running: ptrFloat64(7), Executions: ptrFloat64(77), Errors: ptrFloat64(6)},
		{Type: "TCP", Running: ptrFloat64(8), Executions: ptrFloat64(88), Errors: ptrFloat64(7)},
		{Type: "Traceroute", Running: ptrFloat64(9), Executions: ptrFloat64(99), Errors: ptrFloat64(8)},
	}
	if !reflect.DeepEqual(got.Diagnostics.Checks, want) {
		t.Fatalf("checks = %+v, want %+v", got.Diagnostics.Checks, want)
	}
}
