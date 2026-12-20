package main

func syntheticMonitoringSpecs() []entitySpec {
	// The agent's /ready deliberately returns 503 until the probe has
	// connected to Grafana Cloud, which makes it the one endpoint that
	// distinguishes "process is up" from "probe is actually working".
	const base = "http://127.0.0.1:4050"
	return []entitySpec{
		{
			Key:         "running",
			Name:        "Probe running",
			Component:   componentBinarySensor,
			DeviceClass: "running",
			Probe:       probe{Kind: probeHTTPStatus, URL: base + "/"},
		},
		{
			Key:         "connected",
			Name:        "Connected to Grafana Cloud",
			Component:   componentBinarySensor,
			DeviceClass: "connectivity",
			Probe:       probe{Kind: probeHTTPStatus, URL: base + "/ready"},
		},
	}
}

func init() {
	registerApp("grafana_sm", appRegistration{
		model: "Grafana Synthetic Monitoring Probe",
		specs: syntheticMonitoringSpecs,
	})
	registerApp("grafana_sm_browser", appRegistration{
		model: "Grafana Synthetic Monitoring Probe with Browser Checks",
		specs: syntheticMonitoringSpecs,
	})
}
