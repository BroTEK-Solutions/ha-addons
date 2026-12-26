package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStatusAPIEgress(t *testing.T) {
	for _, tc := range []struct {
		name, config, api, gateway string
	}{
		{
			name:    "defaults",
			config:  `{"cluster":"example","allowed_endpoints":["db.invalid:5432"]}`,
			api:     "private-datasource-connect-api-example.grafana.net:443",
			gateway: "private-datasource-connect-example.grafana.net:22",
		},
		{
			name:    "region format and custom domain",
			config:  `{"cluster":"example","region_format":true,"domain":"example.invalid","allowed_endpoints":["db.invalid:5432"]}`,
			api:     "private-datasource-connect-api.example.example.invalid:443",
			gateway: "private-datasource-connect.example.example.invalid:22",
		},
		{
			name:    "API override only",
			config:  `{"cluster":"example","region_format":true,"domain":"example.invalid","api_fqdn":"signer.invalid","allowed_endpoints":["db.invalid:5432"]}`,
			api:     "signer.invalid:443",
			gateway: "private-datasource-connect.example.example.invalid:22",
		},
		{
			name:    "gateway override only",
			config:  `{"cluster":"example","domain":"example.invalid","gateway_fqdn":"gateway.invalid","allowed_endpoints":["db.invalid:5432"]}`,
			api:     "private-datasource-connect-api-example.example.invalid:443",
			gateway: "gateway.invalid:22",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dial := func(_ context.Context, network, endpoint string) (net.Conn, error) {
				if network != "tcp" {
					return nil, errors.New("unexpected network")
				}
				switch endpoint {
				case tc.api:
					conn, peer := net.Pipe()
					_ = peer.Close()
					return conn, nil
				case tc.gateway, "db.invalid:5432":
					return nil, errors.New("connect: connection refused")
				default:
					return nil, errors.New("unexpected endpoint")
				}
			}
			handler, err := newHandlerWithDial(writeOptions(t, tc.config), "http://127.0.0.1:1/metrics", dial)
			if err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/status", nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status API returned HTTP %d", recorder.Code)
			}
			var result struct {
				Egress *struct {
					SigningAPI endpointStatus `json:"signing_api"`
					SSHGateway endpointStatus `json:"ssh_gateway"`
				} `json:"egress"`
				Endpoints []endpointStatus `json:"endpoints"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Egress == nil {
				t.Fatal("status response has no PDC egress results")
			}
			if got := result.Egress.SigningAPI; got.Endpoint != tc.api || !got.Reachable {
				t.Errorf("signing API = %+v, want reachable %s", got, tc.api)
			}
			if got := result.Egress.SSHGateway; got.Endpoint != tc.gateway || got.Reachable || got.Detail != "host reachable, but nothing is listening on that port" {
				t.Errorf("SSH gateway = %+v, want refused TCP connection to %s", got, tc.gateway)
			}
			if len(result.Endpoints) != 1 || result.Endpoints[0].Detail != result.Egress.SSHGateway.Detail {
				t.Errorf("allowlist and egress must explain the same failure alike: %+v", result.Endpoints)
			}
		})
	}
}
