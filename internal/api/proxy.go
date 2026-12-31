package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

// slugFromHost extracts "blog" from "blog.localhost:8081".
func slugFromHost(host, baseDomain string) (string, bool) {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	slug, ok := strings.CutSuffix(strings.ToLower(host), "."+strings.ToLower(baseDomain))
	return slug, ok && slug != "" && !strings.Contains(slug, ".")
}

// Proxy routes <slug>.<base domain> to the live container of that application.
func (s *Server) Proxy() http.Handler {
	// Addresses are cached briefly because looking one up can mean running the Docker CLI.
	type entry struct {
		addr    string
		expires time.Time
	}
	var cache sync.Map
	upstream := func(ctx context.Context, container string, port int) (string, error) {
		if v, ok := cache.Load(container); ok && time.Now().Before(v.(entry).expires) {
			return v.(entry).addr, nil
		}
		addr, err := s.Engine.Upstream(ctx, container, port)
		if err == nil {
			cache.Store(container, entry{addr, time.Now().Add(5 * time.Second)})
		}
		return addr, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slug, ok := slugFromHost(r.Host, s.BaseDomain)
		if !ok {
			http.Error(w, "No application at this address.", http.StatusNotFound)
			return
		}
		var container string
		var port int
		err := s.DB.QueryRow(r.Context(), `SELECT d.container, d.port FROM apps a
			JOIN deployments d ON d.id=a.current_deployment_id WHERE a.slug=$1`, slug).Scan(&container, &port)
		if err != nil {
			http.Error(w, "No application at this address.", http.StatusNotFound)
			return
		}
		addr, err := upstream(r.Context(), container, port)
		if err != nil {
			http.Error(w, "The application is not running.", http.StatusBadGateway)
			return
		}
		(&httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(&url.URL{Scheme: "http", Host: addr})
			p.Out.Host = p.In.Host
			p.SetXForwarded()
		}}).ServeHTTP(w, r)
	})
}
