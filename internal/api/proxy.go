package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

func hostname(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// AllowedHost limits certificate requests to names that DEPLO actually serves.
func (s *Server) AllowedHost(ctx context.Context, host string) error {
	if host == s.PanelDomain && host != "" {
		return nil
	}
	var ok bool
	slug, _ := slugFromHost(host, s.BaseDomain)
	err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM apps WHERE ($1<>'' AND slug=$1) OR (domain<>'' AND domain=$2))`,
		slug, hostname(host)).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("unknown host")
	}
	return nil
}

// slugFromHost extracts "blog" from "blog.localhost:8081".
func slugFromHost(host, baseDomain string) (string, bool) {
	slug, ok := strings.CutSuffix(hostname(host), "."+strings.ToLower(baseDomain))
	return slug, ok && slug != "" && !strings.Contains(slug, ".")
}

// Proxy routes <slug>.<base domain> and custom domains to the live container of an application.
// The panel domain, when set, is served by DEPLO itself.
func (s *Server) Proxy() http.Handler {
	panel := s.Handler()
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
		host := hostname(r.Host)
		if host == s.PanelDomain && host != "" {
			panel.ServeHTTP(w, r)
			return
		}
		slug, ok := slugFromHost(r.Host, s.BaseDomain)
		if !ok {
			slug = ""
		}
		var container string
		var port int
		err := s.DB.QueryRow(r.Context(), `SELECT d.container, d.port FROM apps a JOIN deployments d ON d.id=a.current_deployment_id
			WHERE ($1<>'' AND a.slug=$1) OR (a.domain<>'' AND a.domain=$2)`, slug, host).Scan(&container, &port)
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
