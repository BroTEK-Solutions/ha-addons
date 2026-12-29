package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

func newSupportBundleDownload(alloyURL string, budget time.Duration, maxBytes int64) (http.Handler, error) {
	target, err := url.Parse(alloyURL)
	if err != nil {
		return nil, err
	}
	local := target.Scheme == "http" && net.ParseIP(target.Hostname()).IsLoopback()
	// Use a fixed sampling interval, with time left over to transfer the ZIP.
	endpoint := (&url.URL{Scheme: target.Scheme, Host: target.Host, Path: "/-/support", RawQuery: "duration=10"}).String()
	// Use a direct request without redirects or compression. Do not reuse a
	// connection: the transport could retry a sampling GET on a reused one.
	transport := &http.Transport{DisableCompression: true, DisableKeepAlives: true}
	origin := http.NewCrossOriginProtection()
	active := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		if r.URL.EscapedPath() != "/support-bundle" {
			http.NotFound(w, r)
			return
		}
		if origin.Check(r) != nil {
			http.Error(w, "download must come from the Alloy status page", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ParseForm() != nil || r.PostForm.Get("confirm") != "yes" {
			http.Error(w, "confirm the support bundle download on the Alloy status page", http.StatusBadRequest)
			return
		}
		if !local {
			http.Error(w, "support bundles require the local Alloy server", http.StatusBadGateway)
			return
		}
		// Alloy serialises collection. Do not queue overlapping ingress downloads.
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			http.Error(w, "a support bundle download is already in progress", http.StatusTooManyRequests)
			return
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			http.Error(w, "could not request the Alloy support bundle", http.StatusBadGateway)
			return
		}
		response, err := transport.RoundTrip(request)
		if ctx.Err() == context.DeadlineExceeded {
			if response != nil {
				_ = response.Body.Close()
			}
			http.Error(w, "support bundle download timed out", http.StatusGatewayTimeout)
			return
		}
		if err != nil {
			http.Error(w, "could not reach Alloy for a support bundle", http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/zip" || response.Header.Get("Content-Encoding") != "" {
			http.Error(w, "Alloy did not return a support bundle", http.StatusBadGateway)
			return
		}
		if response.ContentLength > maxBytes {
			http.Error(w, "support bundle exceeds the download size limit", http.StatusBadGateway)
			return
		}

		// The context bounds upstream reads; an absolute write deadline also
		// bounds a client that stops reading. Leave time for pre-stream errors.
		deadline, _ := ctx.Deadline()
		_ = http.NewResponseController(w).SetWriteDeadline(deadline)
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="alloy-support-bundle.zip"`)
		n, err := io.Copy(w, io.LimitReader(response.Body, maxBytes))
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		if n == maxBytes {
			// Distinguish exact size from overflow without sending an extra byte.
			// Abort rather than mark a truncated download as successful.
			var extra [1]byte
			if _, err := io.ReadFull(response.Body, extra[:]); err != io.EOF {
				panic(http.ErrAbortHandler)
			}
		}
	}), nil
}
