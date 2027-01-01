package api

import (
	"context"
	"regexp"

	"github.com/UNES97/DEPLO/internal/deploy"
)

// link says that an application's variables point at a managed database.
type link struct {
	AppID      int64 `json:"appId"`
	DatabaseID int64 `json:"databaseId"`
}

// mentions reports whether a value names the host, and not a longer name that starts the same way.
func mentions(value, host string) bool {
	return regexp.MustCompile(`(^|[^a-z0-9-])` + regexp.QuoteMeta(host) + `($|[^a-z0-9-])`).MatchString(value)
}

// mapDatabase is what the server map needs before the slower health checks have run.
type mapDatabase struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Engine string `json:"engine"`
}

// links lists the databases and which applications use them.
func (s *Server) links(ctx context.Context, apps []appView) ([]mapDatabase, []link, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, engine, slug FROM databases ORDER BY name`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	databases := []mapDatabase{}
	hosts := map[int64]string{}
	for rows.Next() {
		var m mapDatabase
		var d deploy.Database
		if err := rows.Scan(&m.ID, &m.Name, &m.Engine, &d.Slug); err != nil {
			return nil, nil, err
		}
		databases = append(databases, m)
		hosts[m.ID] = d.Container()
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	found := []link{}
	if len(hosts) == 0 {
		return databases, found, nil
	}
	for _, app := range apps {
		// Variables that can no longer be decrypted simply show no connection.
		env, err := s.env(ctx, app.ID)
		if err != nil {
			continue
		}
		for id, host := range hosts {
			for _, value := range env {
				if mentions(value, host) {
					found = append(found, link{app.ID, id})
					break
				}
			}
		}
	}
	return databases, found, nil
}
