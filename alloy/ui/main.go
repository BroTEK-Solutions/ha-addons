package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed static/*
var staticFiles embed.FS

type supervisorAPI interface {
	Restart(context.Context) error
}

type apiResponse struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

var errInvalidCandidate = errors.New("invalid configuration")

type saveRequest struct {
	Options map[string]any     `json:"options"`
	Secrets map[string]*string `json:"secrets"`
}

type statusResponse struct {
	AlloyReady        bool   `json:"alloy_ready"`
	AlloyHealthy      bool   `json:"alloy_healthy"`
	AlloyHealthDetail string `json:"alloy_health_detail,omitempty"`
	SafeMode          bool   `json:"safe_mode"`
	ManualOverride    bool   `json:"manual_override"`
	RecoveryAvailable bool   `json:"recovery_available"`
	SettingsReadable  bool   `json:"settings_readable"`

	// HostProcesses is always present in /api/status JSON (never omitted),
	// returning {"variant":false,"active":false} on the standard App so callers
	// and the ingress UI share one uniform status schema.
	HostProcesses hostProcessStatus `json:"host_processes"`
}

// hostProcessStatus reports host process visibility. Variant is set only in
// the host-processes variant App's image. Active means its entrypoint found the
// App in the host PID namespace, which Supervisor grants only with protection
// mode off; the standard App never declares host_pid, so both stay false there.
type hostProcessStatus struct {
	Variant bool `json:"variant"`
	Active  bool `json:"active"`
}

func currentHostProcessStatus() hostProcessStatus {
	return hostProcessStatus{Variant: envBool("ALLOY_HOST_PROCESSES_VARIANT"), Active: envBool("ALLOY_HOST_PID")}
}

type fleetReferenceResponse struct {
	Manifest string `json:"manifest"`
	Filename string `json:"filename"`
}

type fleetReferenceRequest struct {
	Selection *fleetStarterSelection `json:"selection"`
}

func newAppHandler(store settingsStore, validator candidateValidator, supervisor supervisorAPI, alloyURL string) (http.Handler, error) {
	return newAppHandlerWithReferences(store, validator, supervisor, nil, alloyURL)
}

func newAppHandlerWithReferences(store settingsStore, validator candidateValidator, supervisor supervisorAPI, references fleetReferenceRenderer, alloyURL string) (http.Handler, error) {
	proxy, err := newAlloyProxy(alloyURL)
	if err != nil {
		return nil, err
	}
	assets, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	supportBundle, err := newSupportBundleDownload(alloyURL, 40*time.Second, 32<<20)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/alloy/", proxy)
	mux.Handle("POST /support-bundle", supportBundle)
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			writeError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
			return
		}
		// Recovery status must remain available even if the settings file
		// itself is unreadable; configuration GET/POST still fail closed.
		settings, err := store.Load(r.Context())
		manualOverride, _ := settings["manual_config_enabled"].(bool)
		ready, _ := probeAlloyEndpoint(r.Context(), alloyURL, "/-/ready", 0)
		healthy, detail := probeAlloyEndpoint(r.Context(), alloyURL, "/-/healthy", 1024)
		writeJSON(w, http.StatusOK, statusResponse{
			AlloyReady:        ready,
			AlloyHealthy:      healthy,
			AlloyHealthDetail: detail,
			SafeMode:          envBool("SAFE_MODE"),
			ManualOverride:    manualOverride,
			RecoveryAvailable: envBool("SAFE_MODE"),
			SettingsReadable:  err == nil,
			HostProcesses:     currentHostProcessStatus(),
		})
	})
	mux.HandleFunc("GET /api/preview", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		settings, err := store.LoadSnapshot(r.Context())
		if err != nil {
			writeError(w, http.StatusBadGateway, errors.New("cannot read saved settings"))
			return
		}
		projected := projectConfig(settings)
		if !projected.ModeConfigured {
			writeError(w, http.StatusBadRequest, errors.New("save Fleet or Local settings before previewing"))
			return
		}
		// Only presence is needed for init's credential pair checks. Do not
		// send stored secrets or the override through the preview renderer.
		delete(projected.Options, "manual_config")
		delete(projected.Options, "manual_config_enabled")
		for key := range projected.Secrets {
			projected.Options[key] = "set"
		}
		config, _, err := renderSaved(r.Context(), projected.Options)
		if err != nil {
			writeRequestError(w, r, http.StatusBadRequest, errors.New("cannot generate a preview from the saved settings"))
			return
		}
		// Additional configuration is verbatim. Refuse a preview that would
		// echo a stored credential copied into a non-secret field.
		for _, key := range secretOptionNames {
			if secret := stringSetting(settings, key, ""); secret != "" && bytes.Contains(config, []byte(secret)) {
				writeError(w, http.StatusBadRequest, errors.New("preview contains a stored secret; use sys.env() instead"))
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"config": string(config)})
	})
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			options, err := store.Load(r.Context())
			if err != nil {
				writeError(w, http.StatusBadGateway, err)
				return
			}
			writeJSON(w, http.StatusOK, projectConfig(options))
		case http.MethodPost:
			if r.Header.Get("Content-Type") != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
				return
			}
			var input saveRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&input); err != nil {
				writeError(w, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
				return
			}
			mode, _ := input.Options["operation_mode"].(string)
			manualOverride, _ := input.Options["manual_config_enabled"].(bool)
			if !manualOverride && mode != "fleet" && mode != "local" {
				writeError(w, http.StatusBadRequest, errors.New("choose Fleet Management or Local configuration before saving"))
				return
			}
			if err := decoder.Decode(&struct{}{}); err != io.EOF {
				writeError(w, http.StatusBadRequest, errors.New("invalid request: only one JSON value is allowed"))
				return
			}
			if err := validateSubmittedSettings(input); err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
			err := store.Update(r.Context(), func(current map[string]any) (map[string]any, error) {
				candidate := mergeOptions(current, input.Options, input.Secrets)
				candidate["restart_required"] = true
				if err := validateModeRequirements(candidate); err != nil {
					return nil, fmt.Errorf("%w: %v", errInvalidCandidate, err)
				}
				if _, err := encodeSettings(candidate); err != nil {
					return nil, err
				}
				if err := validator.Validate(r.Context(), candidate); err != nil {
					return nil, fmt.Errorf("%w: %v", errInvalidCandidate, err)
				}
				if err := r.Context().Err(); err != nil {
					return nil, err
				}
				return candidate, nil
			})
			if err != nil {
				status := http.StatusInternalServerError
				if errors.Is(err, errSettingsTooLarge) {
					status = http.StatusRequestEntityTooLarge
				}
				if errors.Is(err, errInvalidCandidate) {
					status = http.StatusBadRequest
				}
				writeRequestError(w, r, status, err)
				return
			}
			writeJSON(w, http.StatusOK, apiResponse{OK: true, Message: "Configuration saved. Choose Save & apply when ready."})
		default:
			w.Header().Set("Allow", "GET, POST")
			writeError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		}
	})
	mux.HandleFunc("/api/test-connections", func(w http.ResponseWriter, r *http.Request) {
		testConnections(w, r, store)
	})
	mux.HandleFunc("/api/recover", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
			return
		}
		if !envBool("SAFE_MODE") {
			writeError(w, http.StatusForbidden, errors.New("enable Safe mode and restart before resetting saved settings"))
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
			return
		}
		var input struct {
			Confirm bool `json:"confirm"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || !input.Confirm {
			writeError(w, http.StatusBadRequest, errors.New("confirm the settings reset before continuing"))
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			writeError(w, http.StatusBadRequest, errors.New("invalid recovery request"))
			return
		}
		if err := store.Recover(r.Context()); err != nil {
			writeRequestError(w, r, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, apiResponse{OK: true, Message: "Previous settings archived. Configure Alloy again, then disable Safe mode and restart."})
	})

	mux.HandleFunc("POST /api/apply", func(w http.ResponseWriter, r *http.Request) {
		err := applySaved(r.Context(), store, alloyURL)
		if errors.Is(err, errNeedsRestart) {
			requestRestart(w, r, supervisor)
			return
		}
		if err != nil {
			writeRequestError(w, r, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, apiResponse{OK: true, Message: "Alloy configuration reloaded."})
	})
	mux.HandleFunc("/api/restart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
			return
		}
		requestRestart(w, r, supervisor)
	})
	mux.HandleFunc("/api/fleet-reference", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
			return
		}
		if references == nil {
			writeError(w, http.StatusServiceUnavailable, errors.New("Fleet starter pipeline generation is unavailable"))
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
			return
		}
		var input fleetReferenceRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			writeError(w, http.StatusBadRequest, errors.New("invalid request: only one JSON value is allowed"))
			return
		}
		if input.Selection == nil {
			writeError(w, http.StatusBadRequest, errors.New("select starter pipeline telemetry before generating it"))
			return
		}
		// Rendering has no side effects, needs no applied configuration, and no
		// longer requires a configured destination: anything the operator left
		// blank comes back as a placeholder for them to edit. So there is nothing
		// left to gate on beyond the mode and override checks in the renderer.
		settings, err := store.Load(r.Context())
		if err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		starterSettings, err := fleetStarterSettings(settings, *input.Selection)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		manifest, err := references.Render(r.Context(), starterSettings)
		if err != nil {
			writeRequestError(w, r, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, fleetReferenceResponse{
			Manifest: string(manifest),
			Filename: "home-assistant-fleet-pipeline.yaml",
		})
	})
	staticFiles := http.FileServer(http.FS(assets))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		staticFiles.ServeHTTP(w, r)
	}))
	return securityHeaders(withAPIBudget(mux, 30*time.Second)), nil
}

func requestRestart(w http.ResponseWriter, r *http.Request, supervisor supervisorAPI) {
	if err := supervisor.Restart(r.Context()); err != nil {
		writeRequestError(w, r, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusAccepted, apiResponse{OK: true, Message: "Restart requested."})
}

var errNeedsRestart = errors.New("startup inputs changed or unavailable")

func applySaved(ctx context.Context, store settingsStore, alloyURL string) error {
	if envBool("SAFE_MODE") {
		return errNeedsRestart
	}
	return store.Update(ctx, func(settings map[string]any) (map[string]any, error) {
		dir := envOr("CONFIG_DIR", "/etc/alloy")
		startup, err := os.ReadFile(filepath.Join(dir, ".startup"))
		if err != nil || len(startup) == 0 {
			return nil, errNeedsRestart
		}
		config, candidate, err := renderSaved(ctx, settings)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || !bytes.Equal(candidate, startup) {
			return nil, errNeedsRestart
		}
		path := filepath.Join(dir, "config.alloy")
		previous, err := os.ReadFile(path)
		if err != nil {
			return nil, errNeedsRestart
		}
		// Stage both files before replacing either, so rollback needs only a rename.
		stage, err := os.MkdirTemp(dir, ".apply-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(stage)
		old, next := filepath.Join(stage, "previous"), filepath.Join(stage, "next")
		if err := os.WriteFile(old, previous, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(next, config, 0o600); err != nil {
			return nil, err
		}
		if err := os.Rename(next, path); err != nil {
			return nil, err
		}
		reloadErr := reloadAlloy(ctx, alloyURL)
		// A reload response can arrive at the same time as cancellation. The
		// store cannot commit an already cancelled apply, even if Alloy sent 200.
		if err := ctx.Err(); err != nil {
			reloadErr = err
		}
		if reloadErr != nil {
			// When Alloy is unreachable (for example during crash-loop backoff),
			// keep the newly written config.alloy and fall back to a restart so
			// saved fixes take effect instead of reverting to the broken file.
			if errors.Is(reloadErr, errNeedsRestart) {
				return nil, errNeedsRestart
			}
			if restoreErr := os.Rename(old, path); restoreErr != nil {
				return nil, fmt.Errorf("reload failed and could not restore previous configuration: %w", restoreErr)
			}
			return nil, reloadErr
		}
		settings["restart_required"] = false
		return settings, nil
	})
}

func reloadAlloy(ctx context.Context, alloyURL string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(alloyURL, "/")+"/-/reload", nil)
	if err != nil {
		return err
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return errNeedsRestart
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Alloy rejected the reload (HTTP %d). The previous file was restored. Check the App logs", response.StatusCode)
	}
	return nil
}

func probeAlloyEndpoint(ctx context.Context, alloyURL, path string, detailLimit int64) (bool, string) {
	probeContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(probeContext, http.MethodGet, strings.TrimRight(alloyURL, "/")+path, nil)
	if err != nil {
		return false, ""
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return false, ""
	}
	defer response.Body.Close()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return true, ""
	}
	if detailLimit > 0 {
		body, err := io.ReadAll(io.LimitReader(response.Body, detailLimit))
		// Alloy v1.23 reports component types, without instance labels, on this line.
		// Do not publish unrelated errors from the health handler or proxy.
		if err == nil && strings.HasPrefix(string(body), "unhealthy components: ") {
			return false, string(body)
		}
	}
	return false, ""
}

func envBool(key string) bool {
	value, err := strconv.ParseBool(os.Getenv(key))
	return err == nil && value
}

func ingressOnly(sourceIP string, next http.Handler) http.Handler {
	expected := net.ParseIP(sourceIP)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			if r.Method != http.MethodGet {
				w.Header().Set("Allow", "GET")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || expected == nil || !expected.Equal(net.ParseIP(host)) {
			http.Error(w, "ingress access required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, apiResponse{OK: false, Message: err.Error()})
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--migrate-only" {
		store := newFileStore(
			envOr("SETTINGS_FILE", "/data/settings.json"),
			envOr("LEGACY_OPTIONS_FILE", "/data/options.json"),
		)
		if _, err := store.Load(context.Background()); err != nil {
			log.Fatal(err)
		}
		return
	}
	token := os.Getenv("SUPERVISOR_TOKEN")
	if token == "" {
		log.Fatal("SUPERVISOR_TOKEN is required")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	supervisor := newSupervisorClient(envOr("SUPERVISOR_URL", "http://supervisor"), token, client)
	store := newFileStore(envOr("SETTINGS_FILE", "/data/settings.json"), envOr("LEGACY_OPTIONS_FILE", "/data/options.json"))
	// OPTIONS_FILE and LEGACY_OPTIONS_FILE point at the same file today but mean
	// different things: the live Native App options Supervisor maintains, versus
	// the one-time version 1 import source. Keep them separate so repointing the
	// legacy import cannot silently change the validation stability level.
	validator := newAlloyValidator(
		envOr("GENERATOR", "/usr/share/alloy/generate-config.sh"),
		envOr("ALLOY_BIN", "/usr/bin/alloy"),
		envOr("OPTIONS_FILE", "/data/options.json"),
	)
	referenceRenderer := newCommandFleetReferenceRenderer(envOr("GENERATOR", "/usr/share/alloy/generate-config.sh"), validator)
	handler, err := newAppHandlerWithReferences(store, validator, supervisor, referenceRenderer, envOr("ALLOY_URL", "http://127.0.0.1:12345"))
	if err != nil {
		log.Fatal(err)
	}
	server := newHTTPServer(envOr("LISTEN_ADDR", "0.0.0.0:8099"), ingressOnly(envOr("INGRESS_SOURCE_IP", "172.30.32.2"), handler))
	if level := envOr("UI_LOG_LEVEL", "info"); level == "debug" || level == "info" {
		log.Printf("Alloy configuration UI listening on %s", server.Addr)
	}
	log.Fatal(server.ListenAndServe())
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func newHTTPServer(address string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		// Unlike the read-only UIs (10s), Alloy must upload up to 1 MiB,
		// validate it and save it. The API's 30s context cancels subprocesses;
		// 45s leaves room to send its result. The proxy uses idle deadlines
		// instead so active Alloy streams can outlive a single API exchange.
		WriteTimeout: 45 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
}

// Bound work as well as socket writes: http.Server.WriteTimeout alone does not
// cancel a request context or the validation processes attached to it.
func withAPIBudget(next http.Handler, budget time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			ctx, cancel := context.WithTimeout(r.Context(), budget)
			defer cancel()
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}

func writeRequestError(w http.ResponseWriter, r *http.Request, status int, err error) {
	if errors.Is(r.Context().Err(), context.DeadlineExceeded) {
		writeError(w, http.StatusGatewayTimeout, errors.New("request timed out; retry when Alloy is ready"))
		return
	}
	writeError(w, status, err)
}
