package main

import (
	"bufio"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAlloyProxyMakesHTMLBaseIngressRelative(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<html><head><base href="/alloy/" /></head></html>`)
	}))
	defer upstream.Close()

	proxy, err := newAlloyProxy(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/alloy/", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	response := httptest.NewRecorder()
	proxy.ServeHTTP(response, request)

	want := `<html><head><base href="./" /></head></html>`
	if response.Code != http.StatusOK || response.Body.String() != want {
		t.Fatalf("proxy response = %d %q, want %q", response.Code, response.Body.String(), want)
	}
	if response.Header().Get("Content-Encoding") != "" {
		t.Fatalf("rewritten HTML is still encoded: %q", response.Header().Get("Content-Encoding"))
	}
}

func TestAlloyProxyResolvesDeepLinkNavigation(t *testing.T) {
	const component = "/alloy/component/custom.module/nested%2Fid%20%26%22%3C"
	const query = "?filter=a%2Bb&empty=&q=1%202"
	const api = "/alloy/api/v0/web/components/custom.module/nested%2Fid"
	const document = `<!doctype html><html><head><base href="/alloy/" /></head><body>` +
		`<a href="graph">Graph</a><a href="./api/v0/web/components/custom.module/nested%2Fid?filter=a%2Bb&amp;empty=&amp;q=1%202">Details</a></body></html>`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Request-URI", r.RequestURI)
		switch r.URL.EscapedPath() {
		case component, component + "/":
			if r.URL.Query().Has("redirect") {
				w.Header().Set("Location", api+query+"#details")
				w.WriteHeader(http.StatusFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, document)
		default:
			_, _ = io.WriteString(w, r.RequestURI)
		}
	}))
	defer upstream.Close()

	app, err := newAppHandler(&fakeStore{}, fakeValidator{}, &fakeSupervisor{}, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, prefix, path string
		app                http.Handler
	}{
		{"root", "", component, app},
		{"ingress", "/api/hassio_ingress/test-session", component + "/", http.StripPrefix("/api/hassio_ingress/test-session", app)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const origin = "https://ingress.example.test"
			get := func(target string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				tc.app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
				return w
			}
			pageURL := origin + tc.prefix + tc.path
			response := get(pageURL + query)
			if got := response.Header().Get("X-Test-Request-URI"); response.Code != http.StatusOK || got != tc.path+query {
				t.Fatalf("deep link status = %d, upstream URI = %q, want 200 and %q", response.Code, got, tc.path+query)
			}
			body := response.Body.String()
			base := ingressLink(t, pageURL+query, body, `<base href="([^"]+)"`)
			if want := origin + tc.prefix + "/alloy/"; base != want {
				t.Errorf("deep link base = %q, want %q", base, want)
			}
			for _, link := range []struct{ label, uri string }{{"Graph", "/alloy/graph"}, {"Details", api + query}} {
				target := ingressLink(t, base, body, `<a href="([^"]+)">`+link.label+`</a>`)
				if want := origin + tc.prefix + link.uri; target != want {
					t.Errorf("%s link = %q, want %q", link.label, target, want)
					continue
				}
				followed := get(target)
				if followed.Code != http.StatusOK || followed.Body.String() != link.uri {
					t.Errorf("%s link response = %d %q, want 200 %q", link.label, followed.Code, followed.Body.String(), link.uri)
				}
			}

			redirectURL := pageURL + "?redirect=1"
			redirect := get(redirectURL)
			if redirect.Code != http.StatusFound {
				t.Fatalf("redirect = %d, want 302", redirect.Code)
			}
			page, err := url.Parse(redirectURL)
			if err != nil {
				t.Fatal(err)
			}
			location, err := page.Parse(redirect.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			if want := origin + tc.prefix + api + query + "#details"; location.String() != want {
				t.Errorf("deep link redirect = %q, want %q", location, want)
			}
		})
	}
}

func TestAlloyProxyPreservesPrefixedPath(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	defer upstream.Close()

	proxy, err := newAlloyProxy(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/alloy/graph", nil)
	response := httptest.NewRecorder()
	proxy.ServeHTTP(response, request)

	if response.Code != http.StatusOK || response.Body.String() != "/alloy/graph" {
		t.Fatalf("proxy response = %d %q", response.Code, response.Body.String())
	}
}

func TestAlloyProxyPreservesInboundRequestAndStripsForwardingHeaders(t *testing.T) {
	type capturedRequest struct {
		host           string
		acceptEncoding string
		requestURI     string
		escapedPath    string
		rawQuery       string
		forwarded      map[string][]string
	}
	var got capturedRequest
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = capturedRequest{
			host:           r.Host,
			acceptEncoding: r.Header.Get("Accept-Encoding"),
			requestURI:     r.RequestURI,
			escapedPath:    r.URL.EscapedPath(),
			rawQuery:       r.URL.RawQuery,
			forwarded: map[string][]string{
				"X-Forwarded-For":   r.Header.Values("X-Forwarded-For"),
				"X-Forwarded-Host":  r.Header.Values("X-Forwarded-Host"),
				"X-Forwarded-Proto": r.Header.Values("X-Forwarded-Proto"),
				"Forwarded":         r.Header.Values("Forwarded"),
			},
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	proxy, err := newAlloyProxy(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}

	const rawTarget = "/alloy/component%2Fdetail/sub%20path?filter=a%2Bb&empty=&q=1%202"
	request := httptest.NewRequest(http.MethodGet, rawTarget, nil)
	request.Host = "ingress.example.test:8123"
	request.Header.Set("Accept-Encoding", "gzip")
	request.Header.Set("Connection", "Accept-Encoding")
	request.Header.Set("X-Forwarded-For", "203.0.113.10")
	request.Header.Set("X-Forwarded-Host", "spoofed.invalid")
	request.Header.Set("X-Forwarded-Proto", "https")
	request.Header.Set("Forwarded", "for=203.0.113.10;host=spoofed.invalid;proto=https")

	response := httptest.NewRecorder()
	proxy.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("proxy status = %d, want 200", response.Code)
	}
	if got.host != "ingress.example.test:8123" {
		t.Fatalf("upstream Host = %q, want %q", got.host, "ingress.example.test:8123")
	}
	if got.acceptEncoding != "identity" {
		t.Fatalf("upstream Accept-Encoding = %q, want %q", got.acceptEncoding, "identity")
	}
	if got.requestURI != rawTarget {
		t.Fatalf("upstream RequestURI = %q, want %q", got.requestURI, rawTarget)
	}
	if got.escapedPath != "/alloy/component%2Fdetail/sub%20path" {
		t.Fatalf("upstream EscapedPath = %q, want %q", got.escapedPath, "/alloy/component%2Fdetail/sub%20path")
	}
	if got.rawQuery != "filter=a%2Bb&empty=&q=1%202" {
		t.Fatalf("upstream RawQuery = %q, want %q", got.rawQuery, "filter=a%2Bb&empty=&q=1%202")
	}
	for name, values := range got.forwarded {
		if len(values) != 0 {
			t.Errorf("upstream received forwarding header %s = %q, want absent", name, values)
		}
	}
}

func TestAlloyStatusViewKeepsIngressNavigation(t *testing.T) {
	app, err := newAppHandler(&fakeStore{}, fakeValidator{}, &fakeSupervisor{}, "http://unused.example.test")
	if err != nil {
		t.Fatal(err)
	}
	const configURL = "https://ingress.example.test/api/hassio_ingress/test-session/"
	ingress := http.StripPrefix("/api/hassio_ingress/test-session", app)
	config := httptest.NewRecorder()
	ingress.ServeHTTP(config, httptest.NewRequest(http.MethodGet, configURL, nil))
	statusURL := ingressLink(t, configURL, config.Body.String(), `<a [^>]*href="([^"]+)"[^>]*>Alloy status`)
	if statusURL != configURL+"status.html" {
		t.Fatalf("status link = %q, want the local status page under ingress", statusURL)
	}
	status := httptest.NewRecorder()
	ingress.ServeHTTP(status, httptest.NewRequest(http.MethodGet, statusURL, nil))
	if status.Code != http.StatusOK {
		t.Fatalf("status shell = %d, want 200 without Alloy", status.Code)
	}
	if got := ingressLink(t, statusURL, status.Body.String(), `<iframe [^>]*src="([^"]+)"`); got != configURL+"alloy/" {
		t.Fatalf("Alloy frame URL = %q, want %q", got, configURL+"alloy/")
	}
	backURL := ingressLink(t, statusURL, status.Body.String(), `<a [^>]*href="([^"]+)"[^>]*>Configuration</a>`)
	back := httptest.NewRecorder()
	ingress.ServeHTTP(back, httptest.NewRequest(http.MethodGet, backURL, nil))
	if backURL != configURL || back.Code != http.StatusOK || back.Body.String() != config.Body.String() {
		t.Fatalf("Configuration returned %d at %q, want the original page at %q", back.Code, backURL, configURL)
	}
}

func TestAlloyProxyRecoversUnavailableDocuments(t *testing.T) {
	var ready atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "Alloy UI: "+r.RequestURI)
	}))
	defer upstream.Close()
	app, err := newAppHandler(&fakeStore{}, fakeValidator{}, &fakeSupervisor{}, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	const base = "https://ingress.example.test/api/hassio_ingress/test-session/"
	const deepPath = "alloy/component/a%2Fb?filter=a%2Bb&empty="
	ingress := http.StripPrefix("/api/hassio_ingress/test-session", app)
	get := func(target, dest, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		if dest != "" {
			r.Header.Set("Sec-Fetch-Dest", dest)
		}
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		ingress.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		name, path, dest, accept string
		document                 bool
	}{
		{"iframe", "alloy/", "iframe", "*/*", true},
		{"deep document", deepPath, "document", "text/html", true},
		{"legacy navigation", "alloy/", "", "text/html,application/xhtml+xml,*/*;q=0.8", true},
		{"script", "alloy/assets/app.js", "script", "text/html", false},
		{"fetch", "alloy/api/v0/web/graph", "empty", "*/*", false},
		{"wildcard", "alloy/api/v0/web/graph", "", "*/*", false},
		{"unacceptable HTML", "alloy/", "", "text/html;q=0,*/*", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := base + tc.path
			response := get(target, tc.dest, tc.accept)
			wantType := "text/plain"
			if tc.document {
				wantType = "text/html"
			}
			if response.Code != http.StatusBadGateway || !strings.HasPrefix(response.Header().Get("Content-Type"), wantType+";") {
				t.Fatalf("unavailable proxy = %d %q, want 502 %s", response.Code, response.Header().Get("Content-Type"), wantType)
			}
			if !tc.document {
				if response.Body.String() != "Alloy is not ready\n" {
					t.Fatalf("non-document error = %q", response.Body.String())
				}
				return
			}
			body := response.Body.String()
			if back := ingressLink(t, target, body, `<a [^>]*href="([^"]+)"[^>]*target="_parent"[^>]*>Back to Configuration</a>`); back != base {
				t.Fatalf("recovery back URL = %q, want %q", back, base)
			}
			retry := ingressLink(t, target, body, `<a [^>]*href="([^"]+)"[^>]*>Retry</a>`)
			if retry != target {
				t.Fatalf("retry URL = %q, want %q", retry, target)
			}
			ready.Store(true)
			defer ready.Store(false)
			response = get(retry, tc.dest, tc.accept)
			if want := "Alloy UI: /" + tc.path; response.Code != http.StatusOK || response.Body.String() != want {
				t.Fatalf("retry = %d %q, want 200 %q", response.Code, response.Body.String(), want)
			}
		})
	}
}

func ingressLink(t *testing.T, base, document, pattern string) string {
	t.Helper()
	match := regexp.MustCompile(pattern).FindStringSubmatch(document)
	if match == nil {
		t.Fatalf("missing ingress navigation element matching %q", pattern)
	}
	ref := html.UnescapeString(match[1])
	page, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := page.Parse(ref)
	if err != nil {
		t.Fatal(err)
	}
	return resolved.String()
}

func TestAlloyProxyBoundsUnresponsiveUpstream(t *testing.T) {
	for _, mode := range []string{"headers", "html", "stream"} {
		t.Run(mode, func(t *testing.T) {
			stopped := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(stopped)
				if mode != "headers" {
					contentType := "text/html"
					if mode == "stream" {
						contentType = "text/event-stream"
					}
					w.Header().Set("Content-Type", contentType)
					_, _ = io.WriteString(w, "initial")
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}))
			defer upstream.Close()
			proxy, err := newAlloyProxyWithBudgets(upstream.URL, 100*time.Millisecond, 200*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(proxy)
			defer server.Close()
			client := &http.Client{Timeout: time.Second}
			began := time.Now()
			response, err := client.Get(server.URL + "/alloy/")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			_, readErr := io.ReadAll(response.Body)
			if elapsed := time.Since(began); elapsed > 750*time.Millisecond {
				t.Fatalf("stalled %s lasted %s; only the client timeout released it", mode, elapsed)
			}
			if mode == "stream" {
				if readErr == nil {
					t.Fatal("stalled stream was reported as complete")
				}
			} else if response.StatusCode != http.StatusBadGateway {
				t.Fatalf("stalled %s status = %d", mode, response.StatusCode)
			}
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("upstream request survived timeout")
			}
		})
	}
}

func TestAlloyProxyKeepsLiveStreamsOpen(t *testing.T) {
	t.Run("debug", func(t *testing.T) {
		const idleBudget = 100 * time.Millisecond
		for _, id := range []string{"prometheus.scrape.local", "custom.module/prometheus.scrape.local", "remotecfg/custom.module/prometheus.scrape.local"} {
			t.Run(id, func(t *testing.T) {
				t.Parallel()
				stopped := make(chan struct{})
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					defer close(stopped)
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					_, _ = io.WriteString(w, "first|;|")
					w.(http.Flusher).Flush()
					select {
					case <-r.Context().Done():
						return
					case <-time.After(3 * idleBudget):
					}
					_, _ = io.WriteString(w, "second|;|")
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				}))
				defer upstream.Close()
				proxy, err := newAlloyProxyWithBudgets(upstream.URL, time.Second, idleBudget)
				if err != nil {
					t.Fatal(err)
				}
				server := httptest.NewServer(proxy)
				defer server.Close()
				client := &http.Client{Timeout: 3 * time.Second}
				response, err := client.Get(server.URL + "/alloy/api/v0/web/debug/" + id + "?sampleProb=1")
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				if response.StatusCode != http.StatusOK {
					t.Fatalf("debug status = %d, want 200", response.StatusCode)
				}
				for _, want := range []string{"first|;|", "second|;|"} {
					chunk := make([]byte, len(want))
					if _, err := io.ReadFull(response.Body, chunk); err != nil || string(chunk) != want {
						t.Fatalf("debug chunk = %q, %v; want %q", chunk, err, want)
					}
				}
				if err := response.Body.Close(); err != nil {
					t.Fatal(err)
				}
				select {
				case <-stopped:
				case <-time.After(time.Second):
					t.Fatal("upstream debug request survived client disconnect")
				}
			})
		}
	})

	t.Run("graph", func(t *testing.T) {
		const headerBudget = 100 * time.Millisecond
		for _, tc := range []struct {
			path string
			want int
		}{
			{"/alloy/api/v0/web/graph", http.StatusOK},
			{"/alloy/api/v0/web/graph/custom.module", http.StatusOK},
			{"/alloy/api/v0/web/graph/remotecfg/custom.module/nested.module", http.StatusOK},
			{"/alloy/graph", http.StatusBadGateway},
			{"/alloy/api/v0/web/graphical", http.StatusBadGateway},
			{"/alloy/api/v0/web/remotecfg/components", http.StatusBadGateway},
		} {
			t.Run(tc.path, func(t *testing.T) {
				t.Parallel()
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					select {
					case <-r.Context().Done():
						return
					case <-time.After(3 * headerBudget):
					}
					_, _ = io.WriteString(w, "[]|;|")
					w.(http.Flusher).Flush()
				}))
				defer upstream.Close()
				proxy, err := newAlloyProxyWithBudgets(upstream.URL, headerBudget, time.Second)
				if err != nil {
					t.Fatal(err)
				}
				response := httptest.NewRecorder()
				proxy.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.path+"?window=15", nil))
				if response.Code != tc.want {
					t.Fatalf("graph status = %d, want %d", response.Code, tc.want)
				}
				if tc.want == http.StatusOK && response.Body.String() != "[]|;|" {
					t.Fatalf("graph body = %q, want %q", response.Body.String(), "[]|;|")
				}
			})
		}
	})
}

func TestAlloyProxyPreservesActiveStreamBeyondServerWriteTimeout(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 6; i++ {
			_, _ = io.WriteString(w, "data: ready\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(60 * time.Millisecond):
			}
		}
	}))
	defer upstream.Close()
	proxy, err := newAlloyProxyWithBudgets(upstream.URL, 100*time.Millisecond, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(proxy)
	server.Config = newHTTPServer("", proxy)
	server.Config.WriteTimeout = 100 * time.Millisecond
	server.Start()
	defer server.Close()
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(server.URL + "/alloy/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("active stream truncated: %v", err)
	}
	if string(body) != strings.Repeat("data: ready\n\n", 6) {
		t.Fatalf("stream = %q", body)
	}
}

func TestAlloyProxyBoundsBlockedClientWrites(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		chunk := strings.Repeat("x", 64<<10)
		for i := 0; i < 4096; i++ {
			if _, err := io.WriteString(w, chunk); err != nil {
				return
			}
		}
	}))
	defer upstream.Close()
	proxy, err := newAlloyProxyWithBudgets(upstream.URL, 100*time.Millisecond, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.(*net.TCPConn).SetReadBuffer(1024); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, err = fmt.Fprintf(conn, "GET /alloy/ HTTP/1.1\r\nHost: test\r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d", response.StatusCode)
	}
	// Deliberately leave the body unread. A request-level write deadline was
	// cleared for streaming, so the per-write budget must release this handler.
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("proxy remained blocked on client write")
	}
}
