// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"runtime"

	"miniflux.app/v2/internal/http/middleware"
	"miniflux.app/v2/internal/http/mux"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/template"
	"miniflux.app/v2/internal/version"
	"miniflux.app/v2/internal/worker"
)

const PathPrefix = "/v1"

type handler struct {
	store     *storage.Storage
	pool      *worker.Pool
	router    *mux.ServeMux
	templates *template.Engine
}

// Serve declares API routes for the application.
func Serve(m *mux.ServeMux, store *storage.Storage, pool *worker.Pool,
	t *template.Engine,
) {
	m = m.PrefixGroup(PathPrefix).Use(
		middleware.CrossOriginProtection(),
		WithKeyAuth(store),
		CORS,
		requestUser,
	)

	handler := &handler{
		store:     store,
		pool:      pool,
		router:    m,
		templates: t,
	}

	m.HandleFunc("GET /users", response.JSON(handler.users))
	m.HandleFunc("GET /users/{userID}", response.JSON(handler.userByID))
	m.HandleFunc("DELETE /users/{userID}", response.NoContentJSON(
		handler.removeUser))
	m.HandleFunc("/users/{userID}/mark-all-as-read", response.NoContentJSON(
		handler.markUserAsRead))
	m.HandleFunc("/me", response.JSON(handler.currentUser))

	m.HandleFunc("GET /categories", response.JSON(handler.getCategories))
	m.HandleFunc("DELETE /categories/{categoryID}", response.NoContentJSON(
		handler.removeCategory))
	m.HandleFunc("/categories/{categoryID}/mark-all-as-read",
		response.NoContentJSON(handler.markCategoryAsRead))
	m.HandleFunc("/categories/{categoryID}/feeds", response.JSON(
		handler.getCategoryFeeds))
	m.HandleFunc("/categories/{categoryID}/refresh", response.NoContentJSON(
		handler.refreshCategory))
	m.HandleFunc("/categories/{categoryID}/entries", response.JSON(
		handler.getCategoryEntries))
	m.HandleFunc("/categories/{categoryID}/entries/{entryID}", response.JSON(
		handler.getCategoryEntry))

	m.HandleFunc("GET /feeds", response.JSON(handler.getFeeds))
	m.HandleFunc("GET /feeds/counters", response.JSON(handler.fetchCounters))
	m.HandleFunc("PUT /feeds/refresh", response.NoContentJSON(
		handler.refreshAllFeeds))
	m.HandleFunc("/feeds/{feedID}/refresh", response.NoContentJSON(
		handler.refreshFeed))
	m.HandleFunc("GET /feeds/{feedID}", response.JSON(handler.getFeed))
	m.HandleFunc("DELETE /feeds/{feedID}", response.NoContentJSON(
		handler.removeFeed))
	m.HandleFunc("/feeds/{feedID}/icon", response.JSON(handler.getIconByFeedID))
	m.HandleFunc("/feeds/{feedID}/mark-all-as-read", response.NoContentJSON(
		handler.markFeedAsRead))
	m.HandleFunc("/feeds/{feedID}/entries", response.JSON(handler.getFeedEntries))
	m.HandleFunc("/feeds/{feedID}/entries/{entryID}", response.JSON(
		handler.getFeedEntry))

	m.HandleFunc("/export", handler.exportFeeds)
	m.HandleFunc("/import", response.CreatedJSON(handler.importFeeds))

	m.HandleFunc("GET /entries", response.JSON(handler.getEntries))
	m.HandleFunc("GET /entries/ids", response.JSON(handler.getEntryIDs))
	m.HandleFunc("GET /entries/{entryID}", response.JSON(handler.getEntry))
	m.HandleFunc("/entries/{entryID}/bookmark", response.NoContentJSON(
		handler.toggleBookmark))
	m.HandleFunc("/entries/{entryID}/save", response.AcceptedJSON(
		handler.saveEntry))
	m.HandleFunc("/entries/{entryID}/fetch-content", response.JSON(
		handler.fetchContent))

	m.HandleFunc("/flush-history", response.AcceptedJSON(handler.flushHistory))
	m.HandleFunc("/icons/{iconID}", response.JSON(handler.getIconByIconID))
	m.HandleFunc("/integrations/status", response.JSON(
		handler.getIntegrationsStatus))
	m.HandleFunc("/version", response.JSON(handler.versionHandler))

	m.HandleFunc("GET /api-keys", response.JSON(handler.getAPIKeys))
	m.HandleFunc("/api-keys/{apiKeyID}", response.NoContentJSON(
		handler.deleteAPIKey))

	m = m.Group().Use(middleware.RequireContentType("application/json"))

	m.HandleFunc("POST /users", response.CreatedJSON(handler.createUser))
	m.HandleFunc("PUT /users/{userID}", response.CreatedJSON(handler.updateUser))
	m.HandleFunc("POST /users/{userID}/api-keys", response.CreatedJSON(
		handler.createUserAPIKey))

	m.HandleFunc("POST /categories", response.CreatedJSON(handler.createCategory))
	m.HandleFunc("PUT /categories/{categoryID}", response.CreatedJSON(
		handler.updateCategory))

	m.HandleFunc("/discover", response.JSON(handler.discoverSubscriptions))

	m.HandleFunc("POST /feeds", response.CreatedJSON(handler.createFeed))
	m.HandleFunc("PUT /feeds/{feedID}", response.CreatedJSON(handler.updateFeed))

	m.HandleFunc("POST /import/entries", response.CreatedJSON(
		handler.importEntries))

	m.HandleFunc("PUT /entries", response.NoContentJSON(handler.setEntryStatus))
	m.HandleFunc("PUT /entries/{entryID}", response.CreatedJSON(
		handler.updateEntry))
	m.HandleFunc("PUT /entries/{entryID}/enclosure/{at}", response.NoContentJSON(
		handler.updateEnclosureAt))

	m.HandleFunc("POST /api-keys", response.CreatedJSON(handler.createAPIKey))
}

func (h *handler) versionHandler(w http.ResponseWriter, r *http.Request,
) (*VersionResponse, error) {
	return &VersionResponse{
		Version:   version.Version,
		Commit:    version.Commit,
		BuildDate: version.BuildDate,
		GoVersion: runtime.Version(),
		Compiler:  runtime.Compiler,
		Arch:      runtime.GOARCH,
		OS:        runtime.GOOS,
	}, nil
}
