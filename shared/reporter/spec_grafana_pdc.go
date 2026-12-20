package main

func init() {
	registerApp("grafana_pdc", appRegistration{
		model: "Grafana Private Data Source Connect",
		specs: func() []entitySpec {
			// The PDC agent's own series are not part of a documented contract, so
			// this stays with the endpoint the App's health check already trusts.
			// Tunnel registration state lives in Grafana Cloud, not in the agent.
			return []entitySpec{
				{
					Key:         "responding",
					Name:        "Agent responding",
					Component:   componentBinarySensor,
					DeviceClass: "running",
					Probe:       probe{Kind: probeHTTPStatus, URL: "http://127.0.0.1:8090/metrics"},
				},
			}
		},
	})
}
