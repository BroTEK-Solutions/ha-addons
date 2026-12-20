package main

func init() {
	registerApp("smartctl_exporter", appRegistration{
		model: "S.M.A.R.T. Disk Health Exporter",
		specs: func() []entitySpec {
			// When no storage devices are picked in the App's `devices` option, the
			// exporter service idles intentionally instead of scanning the host. In
			// that state `running` reports OFF, `healthy` reports OFF (no problem),
			// and `version` stays unknown until at least one device is configured.
			const base = "http://127.0.0.1:9633"
			modeFile := envOr("REPORTER_SMARTCTL_MODE_FILE", "/run/smartctl-exporter/mode")
			return []entitySpec{
				{
					Key:         "running",
					Name:        "Exporter running",
					Component:   componentBinarySensor,
					DeviceClass: "running",
					Probe:       probe{Kind: probeHTTPStatus, URL: base + "/metrics"},
				},
				{
					Key:            "healthy",
					Name:           "Healthy",
					Component:      componentBinarySensor,
					DeviceClass:    "problem",
					Invert:         true,
					EntityCategory: "diagnostic",
					Probe:          probe{Kind: probeHTTPStatus, URL: base + "/metrics", IdleFile: modeFile},
				},
				{
					Key:            "version",
					Name:           "Exporter version",
					Component:      componentSensor,
					EntityCategory: "diagnostic",
					Icon:           "mdi:tag-outline",
					Probe: probe{
						Kind:     probeMetricLabel,
						URL:      base + "/metrics",
						Metric:   "smartctl_exporter_build_info",
						Label:    "version",
						IdleFile: modeFile,
					},
				},
			}
		},
	})
}
