package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var startupHostnamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

var settingLabels = map[string]string{
	"fleet_url":             "Fleet Management URL",
	"fleet_username":        "Fleet Management username",
	"gcloud_rw_api_key":     "Grafana Cloud read/write API key",
	"fleet_collector_name":  "Collector display name",
	"fleet_attributes":      "Collector attributes",
	"instance_name":         "Instance name",
	"prometheus_url":        "Prometheus remote-write endpoint",
	"prometheus_username":   "Metrics tenant or username",
	"prometheus_password":   "Metrics token",
	"loki_url":              "Loki push endpoint",
	"loki_username":         "Logs tenant or username",
	"loki_password":         "Logs token",
	"tempo_url":             "Tempo OTLP HTTP endpoint",
	"tempo_username":        "Traces tenant or username",
	"tempo_password":        "Traces token",
	"pyroscope_url":         "Pyroscope endpoint",
	"pyroscope_username":    "Profiles tenant or username",
	"pyroscope_password":    "Profiles token",
	"host_metrics":          "Host metrics",
	"homeassistant_metrics": "Home Assistant Core metrics",
	"alloy_metrics":         "Alloy self-monitoring metrics",
	"smart_metrics":         "S.M.A.R.T. disk metrics",
	"process_metrics":       "Host process metrics",
	"traces_enabled":        "Receive and forward OTLP traces",
	"alloy_profiling":       "Profile Alloy itself",
	"additional_config":     "Additional Alloy configuration",
}

func settingLabel(key string) string {
	if label, ok := settingLabels[key]; ok {
		return label
	}
	return key
}

type candidateValidator interface {
	Validate(context.Context, map[string]any) error
}

type alloyValidator struct {
	generatorPath string
	alloyPath     string
	optionsPath   string
}

func newAlloyValidator(generatorPath, alloyPath, optionsPath string) *alloyValidator {
	return &alloyValidator{generatorPath: generatorPath, alloyPath: alloyPath, optionsPath: optionsPath}
}

// stabilityLevel reads the Native App option Supervisor writes to options.json.
// The startup flag lives there, not in the settings store, so validation must
// match the level Alloy will actually run at.
func (v *alloyValidator) stabilityLevel() string {
	const fallback = "generally-available"
	options, err := readSettings(v.optionsPath)
	if err != nil {
		return fallback
	}
	if level, ok := options["alloy_stability_level"].(string); ok && level != "" {
		return level
	}
	return fallback
}

func (v *alloyValidator) Validate(ctx context.Context, settings map[string]any) error {
	if err := validateModeRequirements(settings); err != nil {
		return err
	}
	if err := v.validateStartupInputs(ctx, settings); err != nil {
		return err
	}
	temporaryDir, err := os.MkdirTemp("", "alloy-candidate-*")
	if err != nil {
		return fmt.Errorf("create candidate directory: %w", err)
	}
	defer os.RemoveAll(temporaryDir)
	configPath := filepath.Join(temporaryDir, "config.alloy")

	manual, _ := settings["manual_config"].(string)
	manualEnabled, _ := settings["manual_config_enabled"].(bool)
	if manualEnabled && strings.TrimSpace(manual) != "" {
		if err := os.WriteFile(configPath, []byte(manual+"\n"), 0o600); err != nil {
			return fmt.Errorf("write manual candidate: %w", err)
		}
	} else {
		command := candidateCommand(ctx, "bash", v.generatorPath)
		command.Env = candidateEnvironment(settings)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		generated, err := command.Output()
		if err != nil {
			return fmt.Errorf("render candidate: %s", limitedMessage(stderr.String()))
		}
		if err := os.WriteFile(configPath, generated, 0o600); err != nil {
			return fmt.Errorf("write generated candidate: %w", err)
		}
	}

	command := candidateCommand(ctx, v.alloyPath, "validate", "--stability.level="+v.stabilityLevel(), configPath)
	command.Env = candidateEnvironment(settings)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("Alloy rejected candidate: %s", limitedMessage(string(output)))
	}
	return nil
}

// Run the actual startup renderer against a private copy. In particular, let
// bashio resolve the Supervisor slug and init choose the journal and host gates.
// None of the settings, lock, backoff or applied files may point at live state.
func renderSaved(ctx context.Context, settings map[string]any) (config, startup []byte, err error) {
	dir, err := os.MkdirTemp("", "alloy-render-*")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	data, err := encodeSettings(settings)
	if err != nil {
		return nil, nil, err
	}
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, nil, err
	}
	command := candidateCommand(ctx, "bashio", envOr("ALLOY_INIT_SCRIPT", "/etc/s6-overlay/s6-rc.d/init-alloy/run"))
	command.Env = append(os.Environ(), "CONFIG_DIR="+dir, "DATA_DIR="+dir, "SETTINGS_FILE="+path,
		"SAFE_MODE_OVERRIDE=false", "RESTART_BACKOFF_MARKER="+filepath.Join(dir, "backoff"),
		"REPORTER_RESTART_BACKOFF_MARKER="+filepath.Join(dir, "reporter-backoff"))
	if err := command.Run(); err != nil {
		return nil, nil, err
	}
	startup, _ = os.ReadFile(filepath.Join(dir, ".startup")) // Missing means restart only.
	config, err = os.ReadFile(filepath.Join(dir, "config.alloy"))
	return config, startup, err
}

func (v *alloyValidator) validateStartupInputs(ctx context.Context, settings map[string]any) error {
	additionalArguments := strings.Fields(stringSetting(settings, "alloy_additional_args", ""))
	if len(additionalArguments) > 0 {
		for _, argument := range additionalArguments {
			if argument == "-h" || argument == "--help" || !strings.HasPrefix(argument, "-") {
				return fmt.Errorf("additional Alloy arguments must use --flag or --flag=value syntax")
			}
		}
		arguments := append([]string{"run"}, additionalArguments...)
		arguments = append(arguments, "--help")
		command := candidateCommand(ctx, v.alloyPath, arguments...)
		command.Env = candidateEnvironment(settings)
		output, err := command.CombinedOutput()
		if err != nil {
			return fmt.Errorf("invalid additional Alloy arguments: %s", limitedMessage(string(output)))
		}
	}

	if optionEnabled(settings, "manual_config_enabled") {
		return nil
	}
	mode, _ := settings["operation_mode"].(string)
	if mode != "fleet" {
		for _, name := range []string{"loki_url", "prometheus_url", "tempo_url", "pyroscope_url"} {
			if err := validateEndpointSetting(name, stringSetting(settings, name, "")); err != nil {
				return err
			}
		}
		for _, name := range []string{"loki_username", "prometheus_username", "tempo_username", "pyroscope_username"} {
			if err := validateRiverString(name, stringSetting(settings, name, "")); err != nil {
				return err
			}
		}
	}
	if mode != "local" {
		if err := validateEndpointSetting("fleet_url", stringSetting(settings, "fleet_url", "")); err != nil {
			return err
		}
		for _, name := range []string{"fleet_username", "fleet_collector_name"} {
			if err := validateRiverString(name, stringSetting(settings, name, "")); err != nil {
				return err
			}
		}
		if err := validateFleetAttributes(stringSetting(settings, "fleet_attributes", "")); err != nil {
			return err
		}
	}
	return validateRiverString("instance_name", stringSetting(settings, "instance_name", "homeassistant"))
}

func validateEndpointSetting(name, value string) error {
	if value == "" {
		return nil
	}
	label := settingLabel(name)
	if strings.ContainsAny(value, "\"\\") || strings.ContainsFunc(value, unicode.IsSpace) {
		return fmt.Errorf("%s is not a valid HTTP(S) URL", label)
	}
	parsed, err := url.ParseRequestURI(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return fmt.Errorf("%s is not a valid HTTP(S) URL", label)
	}
	hostname := parsed.Hostname()
	if strings.Contains(hostname, ":") {
		if zone := strings.LastIndex(hostname, "%"); zone >= 0 {
			hostname = hostname[:zone]
		}
		if net.ParseIP(hostname) == nil {
			return fmt.Errorf("%s is not a valid HTTP(S) URL", label)
		}
	} else if !startupHostnamePattern.MatchString(hostname) {
		return fmt.Errorf("%s is not a valid HTTP(S) URL", label)
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return fmt.Errorf("%s is not a valid HTTP(S) URL", label)
		}
	}
	return nil
}

func validateRiverString(name, value string) error {
	if strings.ContainsAny(value, "\"\\") || strings.ContainsFunc(value, unicode.IsControl) {
		return fmt.Errorf("%s contains a quote, backslash or control character", settingLabel(name))
	}
	return nil
}

func validateFleetAttributes(value string) error {
	if value == "" {
		return nil
	}
	label := settingLabel("fleet_attributes")
	for _, pair := range strings.Split(value, ",") {
		parts := strings.SplitN(pair, "=", 2)
		if len(parts) != 2 || parts[0] == "" {
			return fmt.Errorf("%s entries must use non-empty key=value pairs", label)
		}
		if reservedFleetAttributeNames[parts[0]] {
			return fmt.Errorf("%s key %s is reserved for App targeting", label, parts[0])
		}
		if strings.ContainsAny(pair, "\"\\") {
			return fmt.Errorf("%s entries cannot contain quotes or backslashes", label)
		}
	}
	return nil
}

var reservedFleetAttributeNames = map[string]bool{
	"ha_addon_instance":           true,
	"haos":                        true,
	"journal_path":                true,
	"alloy_container_name":        true,
	"alloy_legacy_container_name": true,
	"ha_addon_slug":               true,
}

func candidateEnvironment(settings map[string]any) []string {
	environment := os.Environ()
	for setting, variable := range map[string]string{
		"operation_mode": "OPERATION_MODE", "loki_url": "LOKI_URL",
		"loki_username": "LOKI_USERNAME", "loki_password": "LOKI_PASSWORD",
		"logs_system": "LOGS_SYSTEM", "logs_homeassistant": "LOGS_HOMEASSISTANT",
		"logs_addons": "LOGS_ADDONS", "logs_exclude_addons": "LOGS_EXCLUDE_ADDONS",
		"logs_max_age": "LOGS_MAX_AGE", "prometheus_url": "PROMETHEUS_URL",
		"prometheus_username": "PROMETHEUS_USERNAME", "prometheus_password": "PROMETHEUS_PASSWORD",
		"instance_name": "INSTANCE_NAME", "metrics_scrape_interval": "METRICS_SCRAPE_INTERVAL",
		"host_metrics": "HOST_METRICS", "homeassistant_metrics": "HOMEASSISTANT_METRICS",
		"alloy_metrics": "ALLOY_METRICS", "smart_metrics": "SMART_METRICS", "process_metrics": "PROCESS_METRICS", "tempo_url": "TEMPO_URL",
		"tempo_username": "TEMPO_USERNAME", "tempo_password": "TEMPO_PASSWORD",
		"traces_enabled": "TRACES_ENABLED", "traces_network_access": "TRACES_NETWORK_ACCESS",
		"pyroscope_url": "PYROSCOPE_URL", "pyroscope_username": "PYROSCOPE_USERNAME",
		"pyroscope_password": "PYROSCOPE_PASSWORD", "alloy_profiling": "ALLOY_PROFILING",
		"fleet_url": "FLEET_URL", "fleet_username": "FLEET_USERNAME",
		"gcloud_rw_api_key": "GCLOUD_RW_API_KEY", "fleet_collector_name": "FLEET_COLLECTOR_NAME",
		"fleet_attributes": "FLEET_ATTRIBUTES", "fleet_default_attributes": "FLEET_DEFAULT_ATTRIBUTES", "fleet_poll_frequency": "FLEET_POLL_FREQUENCY",
		"log_level": "LOG_LEVEL", "live_debugging": "LIVE_DEBUGGING", "additional_config": "ADDITIONAL_CONFIG",
	} {
		if value, present := settings[setting]; present && value != nil {
			environment = append(environment, variable+"="+fmt.Sprint(value))
		}
	}
	// The same gate init-alloy applies before rendering host process metrics.
	environment = append(environment, "HOST_PROCESSES_ACTIVE="+strconv.FormatBool(currentHostProcessStatus().Active))
	return environment
}

func stringSetting(settings map[string]any, key, fallback string) string {
	if value, ok := settings[key].(string); ok && value != "" {
		return value
	}
	return fallback
}

func limitedMessage(message string) string {
	message = strings.TrimSpace(message)
	if len(message) > 4096 {
		return message[:4096] + "…"
	}
	if message == "" {
		return "validation command failed without output"
	}
	return message
}
