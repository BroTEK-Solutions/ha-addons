package main

import (
	"errors"
	"fmt"
	"strings"
)

var secretOptionNames = []string{
	"loki_password",
	"prometheus_password",
	"tempo_password",
	"pyroscope_password",
	"gcloud_rw_api_key",
	"fleet_password",
}

type browserConfig struct {
	Options         map[string]any  `json:"options"`
	Secrets         map[string]bool `json:"secrets"`
	Mode            string          `json:"mode"`
	ModeConfigured  bool            `json:"mode_configured"`
	LegacyHybrid    bool            `json:"legacy_hybrid"`
	RestartRequired bool            `json:"restart_required"`
}

func projectConfig(options map[string]any) browserConfig {
	projected := make(map[string]any, len(options))
	configured := make(map[string]bool, len(secretOptionNames))
	for key, value := range options {
		if key == "restart_required" {
			continue
		}
		if isSecretOption(key) {
			if text, ok := value.(string); ok && text != "" {
				configured[key] = true
			}
			continue
		}
		projected[key] = value
	}
	if configured["fleet_password"] && !configured["gcloud_rw_api_key"] {
		configured["gcloud_rw_api_key"] = true
	}

	mode, explicit := options["operation_mode"].(string)
	validExplicitMode := explicit && (mode == "fleet" || mode == "local")
	if !validExplicitMode {
		mode = inferMode(options)
	}
	return browserConfig{
		Options:         projected,
		Secrets:         configured,
		Mode:            mode,
		ModeConfigured:  validExplicitMode,
		LegacyHybrid:    mode == "legacy-hybrid",
		RestartRequired: optionEnabled(options, "restart_required"),
	}
}

func inferMode(options map[string]any) string {
	hasFleet := optionHasValue(options, "fleet_url")
	hasLocal := false
	for _, key := range []string{"loki_url", "prometheus_url", "tempo_url", "pyroscope_url"} {
		hasLocal = hasLocal || optionHasValue(options, key)
	}
	switch {
	case hasFleet && hasLocal:
		return "legacy-hybrid"
	case hasFleet:
		return "fleet"
	default:
		return "local"
	}
}

func optionHasValue(options map[string]any, key string) bool {
	value, ok := options[key]
	if !ok || value == nil {
		return false
	}
	text, ok := value.(string)
	return !ok || text != ""
}

func optionEnabled(options map[string]any, key string) bool {
	return optionEnabledWithDefault(options, key, false)
}

func optionEnabledWithDefault(options map[string]any, key string, fallback bool) bool {
	value, ok := options[key].(bool)
	if !ok {
		return fallback
	}
	return value
}

func hasNonBlankAdditionalConfig(options map[string]any) bool {
	additional, ok := options["additional_config"].(string)
	return ok && strings.TrimSpace(additional) != ""
}

func localTelemetryActive(options map[string]any, hostProcessesActive bool) bool {
	if optionHasValue(options, "loki_url") {
		return true
	}
	if optionHasValue(options, "prometheus_url") && (optionEnabledWithDefault(options, "host_metrics", true) ||
		optionEnabled(options, "homeassistant_metrics") ||
		optionEnabledWithDefault(options, "alloy_metrics", true) ||
		optionEnabled(options, "smart_metrics") ||
		(hostProcessesActive && optionEnabled(options, "process_metrics"))) {
		return true
	}
	if optionHasValue(options, "tempo_url") && optionEnabled(options, "traces_enabled") {
		return true
	}
	if optionHasValue(options, "pyroscope_url") && optionEnabled(options, "alloy_profiling") {
		return true
	}
	return false
}

func localInactiveTelemetryError(options map[string]any, hostProcessesActive bool) error {
	var actions []string
	if optionHasValue(options, "prometheus_url") {
		metricSwitches := []string{
			settingLabel("host_metrics"),
			settingLabel("homeassistant_metrics"),
			settingLabel("alloy_metrics"),
			settingLabel("smart_metrics"),
		}
		if hostProcessesActive {
			metricSwitches = append(metricSwitches, settingLabel("process_metrics"))
		}
		actions = append(actions, "a metric source ("+joinWithOr(metricSwitches)+")")
	}
	if optionHasValue(options, "tempo_url") {
		actions = append(actions, settingLabel("traces_enabled"))
	}
	if optionHasValue(options, "pyroscope_url") {
		actions = append(actions, settingLabel("alloy_profiling"))
	}
	return fmt.Errorf(
		"Local configuration would not send any telemetry: turn on %s, or add %s",
		joinWithOr(actions),
		settingLabel("additional_config"),
	)
}

func joinWithOr(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " or " + items[1]
	default:
		return strings.Join(items[:len(items)-1], ", ") + ", or " + items[len(items)-1]
	}
}

func validateModeRequirements(options map[string]any) error {
	if optionEnabled(options, "manual_config_enabled") {
		if manual, ok := options["manual_config"].(string); !ok || strings.TrimSpace(manual) == "" {
			return errors.New("manual configuration override requires complete config.alloy contents")
		}
		return nil
	}
	mode, _ := options["operation_mode"].(string)
	switch mode {
	case "fleet":
		if !optionHasValue(options, "fleet_url") {
			return fmt.Errorf("Fleet Management requires %s", settingLabel("fleet_url"))
		}
		if !optionHasValue(options, "fleet_username") {
			return fmt.Errorf("Fleet Management requires the numeric %s", settingLabel("fleet_username"))
		}
		if !optionHasValue(options, "gcloud_rw_api_key") && !optionHasValue(options, "fleet_password") {
			return fmt.Errorf("Fleet Management requires the %s", settingLabel("gcloud_rw_api_key"))
		}
	case "local":
		hasDestination := false
		for _, key := range []string{"loki_url", "prometheus_url", "tempo_url", "pyroscope_url"} {
			if optionHasValue(options, key) {
				hasDestination = true
				break
			}
		}
		if !hasDestination {
			return errors.New("Local configuration requires at least one Loki, Prometheus, Tempo, or Pyroscope destination")
		}
		if optionEnabled(options, "traces_enabled") && !optionHasValue(options, "tempo_url") {
			return fmt.Errorf("%s requires a %s", settingLabel("traces_enabled"), settingLabel("tempo_url"))
		}
		if optionEnabled(options, "alloy_profiling") && !optionHasValue(options, "pyroscope_url") {
			return fmt.Errorf("%s requires a %s", settingLabel("alloy_profiling"), settingLabel("pyroscope_url"))
		}
		if optionEnabled(options, "homeassistant_metrics") && !optionHasValue(options, "prometheus_url") {
			return fmt.Errorf("%s require a %s", settingLabel("homeassistant_metrics"), settingLabel("prometheus_url"))
		}
		if optionEnabled(options, "smart_metrics") && !optionHasValue(options, "prometheus_url") {
			return fmt.Errorf("%s require a %s", settingLabel("smart_metrics"), settingLabel("prometheus_url"))
		}
		hostProcessesActive := currentHostProcessStatus().Active
		// Only where the pipeline can exist, matching init-alloy: a stale
		// selection in an App without host process visibility is ignored.
		if optionEnabled(options, "process_metrics") && hostProcessesActive && !optionHasValue(options, "prometheus_url") {
			return fmt.Errorf("%s require a %s", settingLabel("process_metrics"), settingLabel("prometheus_url"))
		}
		if !localTelemetryActive(options, hostProcessesActive) && !hasNonBlankAdditionalConfig(options) {
			return localInactiveTelemetryError(options, hostProcessesActive)
		}
		for _, prefix := range []string{"loki", "prometheus", "tempo", "pyroscope"} {
			username := optionHasValue(options, prefix+"_username")
			password := optionHasValue(options, prefix+"_password")
			if username != password {
				return fmt.Errorf("%s and %s must be set together", settingLabel(prefix+"_username"), settingLabel(prefix+"_password"))
			}
		}
	default:
		return errors.New("choose Fleet Management or Local configuration before saving")
	}
	return nil
}

func mergeOptions(current, submitted map[string]any, updates map[string]*string) map[string]any {
	merged := make(map[string]any, len(current)+len(submitted))
	sharedKeyUpdate, sharedKeyPresent := updates["gcloud_rw_api_key"]
	sharedKeyChanged := sharedKeyPresent && sharedKeyUpdate != nil
	for key, value := range current {
		if !isSecretOption(key) {
			merged[key] = value
		}
	}
	for key, value := range submitted {
		if !isSecretOption(key) {
			merged[key] = value
		}
	}
	for _, key := range secretOptionNames {
		if key == "fleet_password" && sharedKeyChanged {
			continue
		}
		if update, present := updates[key]; present && update != nil {
			if *update != "" {
				merged[key] = *update
			}
			continue
		}
		if value, present := current[key]; present {
			merged[key] = value
		}
	}
	return merged
}

func isSecretOption(key string) bool {
	for _, secret := range secretOptionNames {
		if key == secret {
			return true
		}
	}
	return false
}

var booleanSettingNames = map[string]bool{
	"logs_system": true, "logs_homeassistant": true, "logs_addons": true,
	"host_metrics": true, "homeassistant_metrics": true, "alloy_metrics": true, "smart_metrics": true, "process_metrics": true,
	"traces_enabled": true, "traces_network_access": true, "alloy_profiling": true,
	"fleet_default_attributes": true, "live_debugging": true, "alloy_disable_telemetry": true, "manual_config_enabled": true,
}

func validateSettingType(key string, value any) error {
	if _, allowed := operationalSettingNames[key]; !allowed && !isSecretOption(key) {
		return fmt.Errorf("unknown setting %q", key)
	}
	if booleanSettingNames[key] {
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s must be a boolean", key)
		}
	} else if _, ok := value.(string); !ok {
		return fmt.Errorf("%s must be a string", key)
	}
	return nil
}

func validateStoredSettingsTypes(settings map[string]any) error {
	for key, value := range settings {
		switch key {
		case "schema_version":
			continue // Load checks the version; Save owns this value.
		case "restart_required":
			if _, ok := value.(bool); !ok {
				return errors.New("restart_required must be a boolean")
			}
		default:
			if err := validateSettingType(key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateSubmittedSettings(input saveRequest) error {
	for key, value := range input.Options {
		if isSecretOption(key) {
			return fmt.Errorf("%s must be supplied through secrets", key)
		}
		if err := validateSettingType(key, value); err != nil {
			return err
		}
	}
	for key := range input.Secrets {
		if !isSecretOption(key) {
			return fmt.Errorf("unknown secret setting %q", key)
		}
	}
	return nil
}
