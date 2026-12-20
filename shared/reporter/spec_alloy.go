package main

func init() {
	registerApp("alloy", appRegistration{
		model: "Grafana Alloy",
		specs: func() []entitySpec {
			const base = "http://127.0.0.1:12345"
			return []entitySpec{
				{
					Key:         "ready",
					Name:        "Ready",
					Component:   componentBinarySensor,
					DeviceClass: "running",
					Probe:       probe{Kind: probeHTTPStatus, URL: base + "/-/ready"},
				},
				{
					Key:            "healthy",
					Name:           "Healthy",
					Component:      componentBinarySensor,
					DeviceClass:    "problem",
					Invert:         true,
					EntityCategory: "diagnostic",
					Probe:          probe{Kind: probeHTTPStatus, URL: base + "/-/healthy"},
				},
				{
					Key:            "config_loaded",
					Name:           "Configuration loaded",
					Component:      componentBinarySensor,
					DeviceClass:    "problem",
					Invert:         true,
					EntityCategory: "diagnostic",
					Probe: probe{
						Kind:   probeMetric,
						URL:    base + "/metrics",
						Metric: "alloy_config_last_load_successful",
					},
				},
				{
					Key:            "version",
					Name:           "Alloy version",
					Component:      componentSensor,
					EntityCategory: "diagnostic",
					Icon:           "mdi:tag-outline",
					Probe: probe{
						Kind:   probeMetricLabel,
						URL:    base + "/metrics",
						Metric: "alloy_build_info",
						Label:  "version",
					},
				},
			}
		},
	})
}
