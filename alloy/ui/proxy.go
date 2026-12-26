package main

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxAlloyHTML = 4 << 20

type alloyProxyBaseKey struct{}

func newAlloyProxy(rawURL string) (http.Handler, error) {
	return newAlloyProxyWithBudgets(rawURL, 10*time.Second, 30*time.Second)
}

func newAlloyProxyWithBudgets(rawURL string, headerBudget, idleBudget time.Duration) (http.Handler, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: headerBudget, KeepAlive: 30 * time.Second}
	newTransport := func(headerTimeout, readBudget time.Duration) *http.Transport {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.ResponseHeaderTimeout = headerTimeout
		// Alloy is a local HTTP/1 server. Connection-level idle deadlines must not
		// be shared by concurrent HTTP/2 streams.
		transport.ForceAttemptHTTP2 = false
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return &idleProxyConn{Conn: conn, readBudget: readBudget, writeBudget: idleBudget}, nil
		}
		return transport
	}
	proxy := httputil.ReverseProxy{
		Transport: newTransport(headerBudget, idleBudget),
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = pr.In.Host
			// HTML has to be rewritten for Home Assistant's tokenized ingress base.
			pr.Out.Header.Set("Accept-Encoding", "identity")
			// Count URL separators below /alloy/. Encoded slashes stay in the
			// component ID, and the browser never sees any upstream path prefix.
			depth := strings.Count(pr.In.URL.EscapedPath(), "/") - 2
			base := "./"
			if depth > 0 {
				base = strings.Repeat("../", depth)
			}
			pr.Out = pr.Out.WithContext(context.WithValue(pr.Out.Context(), alloyProxyBaseKey{}, base))
		},
	}
	proxy.ModifyResponse = func(response *http.Response) error {
		base := response.Request.Context().Value(alloyProxyBaseKey{}).(string)
		if location, ok := strings.CutPrefix(response.Header.Get("Location"), "/alloy/"); ok {
			response.Header.Set("Location", base+location)
		}
		if !strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") {
			return nil
		}
		// HTML is buffered for rewriting, not streamed. Bound its total read
		// time as well as its size even if the upstream keeps dribbling bytes.
		upstreamBody := response.Body
		timer := time.AfterFunc(idleBudget, func() { _ = upstreamBody.Close() })
		defer timer.Stop()
		body, err := io.ReadAll(io.LimitReader(response.Body, maxAlloyHTML+1))
		if err != nil {
			return fmt.Errorf("read Alloy HTML: %w", err)
		}
		_ = response.Body.Close()
		if len(body) > maxAlloyHTML {
			return fmt.Errorf("Alloy HTML exceeds %d bytes", maxAlloyHTML)
		}
		body = bytes.ReplaceAll(body, []byte(`href="/alloy/"`), []byte(`href="`+base+`"`))
		response.Body = io.NopCloser(bytes.NewReader(body))
		response.ContentLength = int64(len(body))
		response.Header.Set("Content-Length", strconv.Itoa(len(body)))
		response.Header.Del("ETag")
		return nil
	}
	proxy.ErrorHandler = writeAlloyProxyError
	streamProxy := proxy
	// Use a separate connection pool: streams must not inherit a read deadline
	// set by a previous bounded request. Dial and write budgets still apply.
	streamProxy.Transport = newTransport(0, 0)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A lifetime WriteTimeout would truncate healthy long-lived streams.
		// Apply a fresh write deadline only while writing/flushing each chunk.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		writer := &idleProxyWriter{ResponseWriter: w, budget: idleBudget}
		if isAlloyStreamPath(r.URL.Path) {
			streamProxy.ServeHTTP(writer, r)
			return
		}
		proxy.ServeHTTP(writer, r)
	}), nil
}

func isAlloyStreamPath(path string) bool {
	endpoint, ok := strings.CutPrefix(path, "/alloy/api/v0/web/")
	if !ok {
		return false
	}
	// Alloy v1.23 registers /graph, /graph/{moduleID:.+} and /debug/{id:.+}.
	// Nested modules and remotecfg IDs are suffixes, not separate endpoints.
	kind, id, hasID := strings.Cut(endpoint, "/")
	switch kind {
	case "graph":
		return !hasID || id != ""
	case "debug":
		return id != ""
	default:
		return false
	}
}

var alloyRecoveryPage = template.Must(template.New("recovery").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>Alloy is not ready</title>
  <link rel="stylesheet" href="{{.Root}}app.css?v=20261226-status-view">
</head>
<body>
  <main>
    <section class="card">
      <h1>Alloy is not ready</h1>
      <p>Alloy may still be starting. Try again, or return to Configuration to check its status.</p>
      <p><a href="{{.Retry}}">Retry</a> · <a href="{{.Root}}" target="_parent">Back to Configuration</a></p>
    </section>
  </main>
</body>
</html>`))

func writeAlloyProxyError(w http.ResponseWriter, r *http.Request, _ error) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAlloyDocumentRequest(r) {
		http.Error(w, "Alloy is not ready", http.StatusBadGateway)
		return
	}
	// Ingress strips its prefix before forwarding. Use relative references
	// based on the escaped path so encoded slashes do not change the depth.
	path := r.URL.EscapedPath()
	root := strings.Repeat("../", strings.Count(strings.TrimPrefix(path, "/"), "/"))
	retry := "./" + path[strings.LastIndexByte(path, '/')+1:]
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		retry += "?" + r.URL.RawQuery
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusBadGateway)
	_ = alloyRecoveryPage.Execute(w, struct{ Root, Retry string }{Root: root, Retry: retry})
}

func isAlloyDocumentRequest(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "document", "iframe", "frame":
		return true
	case "": // Older browsers or intermediaries may not send Fetch Metadata.
		for _, accept := range r.Header.Values("Accept") {
			for entry := range strings.SplitSeq(accept, ",") {
				mediaType, params, err := mime.ParseMediaType(entry)
				if err != nil || mediaType != "text/html" {
					continue
				}
				if q, ok := params["q"]; !ok {
					return true
				} else if weight, err := strconv.ParseFloat(q, 64); err == nil && weight > 0 && weight <= 1 {
					return true
				}
			}
		}
	}
	return false
}

type idleProxyConn struct {
	net.Conn
	readBudget  time.Duration
	writeBudget time.Duration
}

func (c *idleProxyConn) Read(p []byte) (int, error) {
	if c.readBudget != 0 {
		if err := c.Conn.SetReadDeadline(time.Now().Add(c.readBudget)); err != nil {
			return 0, err
		}
	}
	return c.Conn.Read(p)
}

func (c *idleProxyConn) Write(p []byte) (int, error) {
	if err := c.Conn.SetWriteDeadline(time.Now().Add(c.writeBudget)); err != nil {
		return 0, err
	}
	return c.Conn.Write(p)
}

type idleProxyWriter struct {
	http.ResponseWriter
	budget time.Duration
}

func (w *idleProxyWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *idleProxyWriter) Write(p []byte) (int, error) {
	controller := http.NewResponseController(w.ResponseWriter)
	_ = controller.SetWriteDeadline(time.Now().Add(w.budget))
	defer controller.SetWriteDeadline(time.Time{}) //nolint:errcheck -- the next write establishes its own deadline
	return w.ResponseWriter.Write(p)
}

func (w *idleProxyWriter) FlushError() error {
	controller := http.NewResponseController(w.ResponseWriter)
	_ = controller.SetWriteDeadline(time.Now().Add(w.budget))
	defer controller.SetWriteDeadline(time.Time{}) //nolint:errcheck -- the next write establishes its own deadline
	return controller.Flush()
}
