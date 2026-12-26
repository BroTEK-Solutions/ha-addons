package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type connectionTestResult struct {
	Destination string `json:"destination"`
	Status      string `json:"status"`
}

var connectionTestClient = &http.Client{
	Timeout: 4 * time.Second,
	Transport: &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 32 << 10,
	},
	// A redirect can change the origin or turn the empty POST into a GET. Test
	// only the configured service, and never forward its credentials elsewhere.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func testConnections(w http.ResponseWriter, r *http.Request, store settingsStore) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
		return
	}
	var input saveRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	// Unlike save errors, this endpoint never echoes even malformed field names.
	if err := decoder.Decode(&input); err != nil || decoder.Decode(&struct{}{}) != io.EOF || validateSubmittedSettings(input) != nil {
		writeError(w, http.StatusBadRequest, errors.New("invalid connection test request"))
		return
	}
	mode := stringSetting(input.Options, "operation_mode", "")
	if optionEnabled(input.Options, "manual_config_enabled") || (mode != "fleet" && mode != "local") {
		writeError(w, http.StatusBadRequest, errors.New("choose Fleet Management or Local configuration before testing connections"))
		return
	}
	var current map[string]any
	if !envBool("SAFE_MODE") {
		var err error
		current, err = store.LoadSnapshot(r.Context())
		if err != nil {
			writeRequestError(w, r, http.StatusBadGateway, errors.New("saved settings cannot be read"))
			return
		}
	}
	candidate := mergeOptions(current, input.Options, input.Secrets)
	destinations := []string{"fleet"}
	if mode == "local" {
		destinations = []string{"prometheus", "loki", "tempo", "pyroscope"}
	}
	results := make([]connectionTestResult, 0, len(destinations))
	for _, destination := range destinations {
		if optionHasValue(candidate, destination+"_url") {
			results = append(results, connectionTestResult{Destination: destination})
		}
	}
	var probes sync.WaitGroup
	for i := range results {
		probes.Add(1)
		go func() {
			defer probes.Done()
			results[i].Status = probeConnection(r.Context(), candidate, results[i].Destination)
		}()
	}
	probes.Wait()
	writeJSON(w, http.StatusOK, results)
}

func probeConnection(ctx context.Context, settings map[string]any, destination string) string {
	address := stringSetting(settings, destination+"_url", "")
	if err := validateEndpointSetting(destination+"_url", address); err != nil {
		return "invalid_url"
	}
	endpoint, err := url.ParseRequestURI(address)
	if err != nil {
		return "invalid_url"
	}
	username := stringSetting(settings, destination+"_username", "")
	password := stringSetting(settings, destination+"_password", "")

	// Use the same paths as the exporters, but send no telemetry. Fleet's
	// GetConfig RPC is declared NO_SIDE_EFFECTS; it receives neither a collector
	// ID nor any registration, attributes or configuration status.
	var body io.Reader
	contentType := "application/x-protobuf"
	switch destination {
	case "fleet":
		endpoint = endpoint.JoinPath("collector.v1.CollectorService/GetConfig")
		body = strings.NewReader("{}")
		contentType = "application/json"
		password = stringSetting(settings, "gcloud_rw_api_key", password)
		if username == "" || password == "" {
			return "bad_credentials"
		}
	case "prometheus", "loki":
		// A raw Snappy block starts with the uncompressed length. A single
		// zero byte represents an empty protobuf (no samples or log streams).
		body = strings.NewReader("\x00")
	case "tempo":
		endpoint = endpoint.JoinPath("v1/traces")
	case "pyroscope":
		endpoint = endpoint.JoinPath("push.v1.PusherService/Push")
		contentType = "application/proto"
	}
	if (username == "") != (password == "") || strings.Contains(username, ":") {
		return "bad_credentials"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), body)
	if err != nil {
		return "invalid_url"
	}
	request.Header.Set("Content-Type", contentType)
	switch destination {
	case "fleet", "pyroscope":
		request.Header.Set("Connect-Protocol-Version", "1")
	case "prometheus":
		request.Header.Set("Content-Encoding", "snappy")
		request.Header.Set("X-Prometheus-Remote-Write-Version", "0.1.0")
	}
	if username != "" {
		request.SetBasicAuth(username, password)
	}
	response, err := connectionTestClient.Do(request)
	if err != nil {
		if isTimeoutError(err) {
			return "timeout"
		}
		return "unreachable"
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return "bad_credentials"
	case response.StatusCode >= 200 && response.StatusCode < 300:
		return "ok"
	default:
		// An HTTP response proves reachability, but an endpoint can reject an
		// empty write before checking authorisation. Do not treat it as success.
		return "inconclusive"
	}
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
