package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSupportBundleIngress(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	file, err := writer.Create("synthetic.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, "synthetic log entry\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/-/support" || r.URL.RawQuery != "duration=10" || r.ContentLength != 0 {
			t.Errorf("unexpected upstream request: %s %s (body length %d)", r.Method, r.RequestURI, r.ContentLength)
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Range") != "" {
			t.Error("support request forwarded client headers")
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Set-Cookie", "fixture=upstream")
		_, _ = w.Write(archive.Bytes())
	}))
	defer upstream.Close()

	app, err := newAppHandler(&fakeStore{}, fakeValidator{}, &fakeSupervisor{}, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "/api/hassio_ingress/test-session"
	const ingressSource = "192.0.2.10"
	ingress := http.StripPrefix(prefix, ingressOnly(ingressSource, app))
	request := func(method, path, body, source, fetchSite string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = source + ":1234"
		r.Header.Set("Sec-Fetch-Site", fetchSite)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Cookie", "fixture=client")
		r.Header.Set("Authorization", "Bearer fixture")
		if method == http.MethodPost {
			r.Header.Set("Range", "bytes=0-1")
		}
		w := httptest.NewRecorder()
		ingress.ServeHTTP(w, r)
		return w
	}
	// Resolve the form as the browser does under a tokenised ingress prefix.
	const base = "https://ingress.example.test" + prefix
	status := request(http.MethodGet, base+"/status.html", "", ingressSource, "same-origin")
	if status.Code != http.StatusOK || hits.Load() != 0 {
		t.Fatalf("status page = %d with %d upstream requests", status.Code, hits.Load())
	}
	download := ingressLink(t, base+"/status.html", status.Body.String(), `<form action="([^"]+)" method="post">`)
	if download != base+"/support-bundle" {
		t.Fatalf("support bundle action = %q, want an ingress-relative download", download)
	}
	for _, tc := range []struct {
		name, method, path, body, source, fetchSite string
		status                                      int
	}{
		{"direct", "POST", download, "confirm=yes", "192.0.2.11", "same-origin", 403},
		{"cross origin", "POST", download, "confirm=yes", ingressSource, "cross-site", 403},
		{"not confirmed", "POST", download, "", ingressSource, "same-origin", 400},
		{"query override", "POST", download + "?duration=30", "confirm=yes", ingressSource, "same-origin", 400},
		{"query confirmation", "POST", download + "?confirm=yes", "", ingressSource, "same-origin", 400},
		{"GET", "GET", download, "", ingressSource, "same-origin", 404},
		{"HEAD", "HEAD", download, "", ingressSource, "same-origin", 404},
		{"raw support", "GET", base + "/-/support", "", ingressSource, "same-origin", 404},
		{"raw reload", "POST", base + "/-/reload", "confirm=yes", ingressSource, "same-origin", 404},
		{"raw profiles", "GET", base + "/debug/pprof/", "", ingressSource, "same-origin", 404},
		{"raw metrics", "GET", base + "/metrics", "", ingressSource, "same-origin", 404},
		{"sibling path", "POST", download + "/reload", "confirm=yes", ingressSource, "same-origin", 404},
		{"encoded alias", "POST", base + "/%73upport-bundle", "confirm=yes", ingressSource, "same-origin", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(tc.method, tc.path, tc.body, tc.source, tc.fetchSite)
			if w.Code != tc.status || hits.Load() != 0 || w.Header().Get("Content-Disposition") != "" {
				t.Errorf("response = %d, upstream requests = %d, attachment = %q", w.Code, hits.Load(), w.Header().Get("Content-Disposition"))
			}
		})
	}
	w := request(http.MethodPost, download, "confirm=yes", ingressSource, "same-origin")
	if w.Code != http.StatusOK || hits.Load() != 1 || !bytes.Equal(w.Body.Bytes(), archive.Bytes()) {
		t.Fatalf("download status = %d with %d upstream requests and %d bytes", w.Code, hits.Load(), w.Body.Len())
	}
	if w.Header().Get("Content-Type") != "application/zip" || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Content-Disposition") != `attachment; filename="alloy-support-bundle.zip"` || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("unexpected download headers: %v", w.Header())
	}
}

func TestSupportBundleSizeLimit(t *testing.T) {
	const limit = 16 << 10
	for _, tc := range []struct {
		name   string
		size   int
		status int
		abort  bool
	}{
		{"declared overflow", limit + 1, http.StatusBadGateway, false},
		{"exact streamed size", limit, http.StatusOK, false},
		{"streamed overflow", limit + 1, http.StatusOK, true},
		{"upstream redirect", 0, http.StatusBadGateway, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/-/support" {
					t.Errorf("unexpected upstream path %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/zip")
				switch tc.name {
				case "declared overflow":
					w.Header().Set("Content-Length", strconv.Itoa(tc.size))
				case "upstream redirect":
					w.Header().Set("Location", "/-/reload")
					w.WriteHeader(http.StatusFound)
					return
				default:
					w.(http.Flusher).Flush() // No Content-Length.
				}
				_, _ = io.WriteString(w, strings.Repeat("x", tc.size))
			}))
			defer upstream.Close()
			handler, err := newSupportBundleDownload(upstream.URL, time.Second, limit)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(handler)
			defer server.Close()
			client := &http.Client{Timeout: 3 * time.Second}
			response := confirmSupportBundle(t, client, server.URL)
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if response.StatusCode != tc.status || (err != nil) != tc.abort {
				t.Fatalf("response = %d, read error = %v, want %d and abort=%v", response.StatusCode, err, tc.status, tc.abort)
			}
			if tc.status == http.StatusOK && (len(body) > limit || (!tc.abort && len(body) != tc.size)) {
				t.Fatalf("received %d bytes for %d from upstream", len(body), tc.size)
			}
			if tc.status != http.StatusOK && response.Header.Get("Content-Disposition") != "" {
				t.Fatal("upstream error offered as an attachment")
			}
		})
	}
}

func TestSupportBundleTimeLimit(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "waiting for headers", true: "streaming body"}[stream], func(t *testing.T) {
			const budget = 750 * time.Millisecond
			const clientBudget = 3 * time.Second
			chunk := strings.Repeat("a", 16<<10)
			stopped := make(chan error, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/zip")
				if stream {
					_, _ = io.WriteString(w, chunk)
					w.(http.Flusher).Flush()
				}
				select {
				case <-r.Context().Done():
					stopped <- r.Context().Err()
				case <-time.After(clientBudget):
					stopped <- nil // Do not hang the test if cancellation is missing.
				}
			}))
			defer upstream.Close()
			handler, err := newSupportBundleDownload(upstream.URL, budget, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(handler)
			defer server.Close()
			client := &http.Client{Timeout: clientBudget}
			start := time.Now()
			response := confirmSupportBundle(t, client, server.URL)
			defer response.Body.Close()
			if stream {
				first := make([]byte, 1)
				if _, err := io.ReadFull(response.Body, first); err != nil || string(first) != "a" || response.StatusCode != http.StatusOK {
					t.Fatalf("stream could not be read before the collector finished: status=%d, err=%v", response.StatusCode, err)
				}
				overlap := confirmSupportBundle(t, client, server.URL)
				_ = overlap.Body.Close()
				if overlap.StatusCode != http.StatusTooManyRequests {
					t.Fatalf("overlapping collection = %d, want 429", overlap.StatusCode)
				}
				if _, err := io.ReadAll(response.Body); err != io.ErrUnexpectedEOF {
					t.Fatalf("timed-out stream read error = %v, want connection abort", err)
				}
			} else if response.StatusCode != http.StatusGatewayTimeout {
				t.Fatalf("timed-out collection status = %d, want 504", response.StatusCode)
			}
			if elapsed := time.Since(start); elapsed > 2*budget {
				t.Fatalf("request lasted %s with a %s budget", elapsed, budget)
			}
			select {
			case err := <-stopped:
				if err == nil {
					t.Fatal("collector request was not cancelled")
				}
			case <-time.After(budget):
				t.Fatal("collector request was not cancelled in time")
			}
		})
	}
}

func confirmSupportBundle(t *testing.T, client *http.Client, serverURL string) *http.Response {
	t.Helper()
	response, err := client.PostForm(serverURL+"/support-bundle", map[string][]string{"confirm": {"yes"}})
	if err != nil {
		t.Fatal(err)
	}
	return response
}
