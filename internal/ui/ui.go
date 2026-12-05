// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/cookie"
	hmw "miniflux.app/v2/internal/http/middleware"
	"miniflux.app/v2/internal/http/mux"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/http/route"
	"miniflux.app/v2/internal/http/securecookie"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/mediaproxy"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/template"
	"miniflux.app/v2/internal/worker"
)

type handler struct {
	router *mux.ServeMux
	store  *storage.Storage
	tpl    *template.Engine
	pool   *worker.Pool

	secureCookie *securecookie.SecureCookie
}

// Serve declares all routes for the user interface.
func Serve(m *mux.ServeMux, store *storage.Storage, pool *worker.Pool,
	templates *template.Engine,
) {
	secureCookie := securecookie.New()
	h := &handler{
		router: m,
		store:  store,
		tpl:    templates,
		pool:   pool,

		secureCookie: secureCookie,
	}

	m = m.Group().Use(hmw.CrossOriginProtection())
	mw := newMiddleware(m, store, secureCookie)

	// public endpoints
	m.Group(func(m *mux.ServeMux) {
		// Static assets.
		m.NameHandleFunc("/data/{filename}", h.showBinaryFile, "binaryFile")
		m.NameHandleFunc("/css/{name}", h.showStylesheet, "stylesheet")
		m.HandleFunc("/favicon.ico", h.showFavicon)
		m.NameHandleFunc("/feed-icon/{externalIconID}", h.showFeedIcon, "feedIcon")
		m.NameHandleFunc("/js/{name}", h.showJavascript, "javascript")
		m.NameHandleFunc("/manifest.json", response.JSON(h.showWebManifest),
			"webManifest")
		m.NameHandleFunc("/offline", h.showOfflinePage, "offline")
		m.HandleFunc("/robots.txt", robotsTxt)

		// Authentication pages.
		m.Group().Use(mw.handleAppSession, mw.contentSecurityPolicy).
			NameHandleFunc("/login", h.checkLogin, "checkLogin")

		// WebAuthn flow
		if config.WebAuthn() {
			m.NameHandleFunc("/webauthn/login/begin", response.JSON(h.beginLogin),
				"webauthnLoginBegin")
			m.NameHandleFunc("/webauthn/login/finish", response.JSON(h.finishLogin),
				"webauthnLoginFinish")
		}

		m.NameHandleFunc("/proxy/{encodedDigest}/{encodedURL}", mediaproxy.Serve,
			"proxy")
	})

	m = m.Group().Use(hmw.WithUserSession(store))

	// OAuth2 flow.
	if config.OAuth2Provider() != "" {
		m.NameHandleFunc("/oauth2/callback/{provider}", h.oauth2Callback,
			"oauth2Callback")
		m.NameHandleFunc("/oauth2/redirect/{provider}", h.oauth2Redirect,
			"oauth2Redirect")
	}

	// Authentication pages.
	m.Group(func(m *mux.ServeMux) {
		m.Use(mw.handleAuthProxy, mw.handleAppSession, mw.contentSecurityPolicy)
		m.NameHandleFunc("/{$}", h.showLoginPage, "login")
	})

	m.Group(func(m *mux.ServeMux) {
		m.Use(mw.userNoRedirect(), mw.handleAppSession)

		m.NameHandleFunc("POST /mark-all-as-read", response.JSON(h.markAllAsRead),
			"markAllAsRead")
		m.NameHandleFunc("/history/flush", response.JSON(h.flushHistory),
			"flushHistory")

		m.NameHandleFunc("POST /session/theme/dark", h.switchDark, "switchDark")
		m.NameHandleFunc("POST /session/theme/light", h.switchLight, "switchLight")
		m.NameHandleFunc("POST /session/theme/system", h.switchLightDark,
			"switchLightDark")

		// Entry pages.
		m.NameHandleFunc("/entry/{entryID}/bookmark",
			response.JSON(h.toggleBookmark), "toggleBookmark")
		m.NameHandleFunc("/entry/{entryID}/inline", h.inlineEntry, "inlineEntry")
		m.NameHandleFunc("/entry/{entryID}/save",
			response.CreatedJSON(h.saveEntry), "saveEntry")
		m.NameHandleFunc("/entry/{entryID}/save-progression/{at}",
			response.CreatedJSON(h.saveEnclosureProgression), "saveEnclosureProgression")

		m.NameHandleFunc("/entries/status", response.JSON(h.updateEntriesStatus),
			"updateEntriesStatus")
		m.NameHandleFunc("/entries/status/count",
			response.JSON(h.updateEntriesStatusCount), "updateEntriesStatusCount")

		m.NameHandleFunc("/feed/{feedID}/entry/{entryID}/download", h.downloadEntry,
			"downloadEntry")

		if config.WebAuthn() {
			// WebAuthn flow
			m.NameHandleFunc("/webauthn/deleteall",
				response.NoContentJSON(h.deleteAllCredentials), "webauthnDeleteAll")
			m.NameHandleFunc("/webauthn/{credentialHandle}/delete",
				response.NoContentJSON(h.deleteCredential), "webauthnDelete")
		}
	})

	m = m.Group().Use(mw.userWithRedirect(), mw.handleAppSession,
		mw.contentSecurityPolicy)
	m.NameHandleFunc("POST /logout", h.logout, "logout")

	// New subscription pages.
	m.NameHandleFunc("GET /subscribe", h.showAddSubscriptionPage,
		"addSubscription")
	m.NameHandleFunc("POST /subscribe", h.submitSubscription,
		"submitSubscription")
	m.NameHandleFunc("/subscriptions", h.showChooseSubscriptionPage,
		"chooseSubscription")
	m.NameHandleFunc("/bookmarklet", h.bookmarklet, "bookmarklet")

	// Unread page.
	m.NameHandleFunc("/unread", h.showUnreadPage, "unread")

	// History pages.
	m.NameHandleFunc("/history", h.showHistoryPage, "history")

	// Bookmark pages.
	m.NameHandleFunc("/starred", h.showStarredPage, "starred")

	// Search pages.
	m.NameHandleFunc("/search", h.showSearchPage, "search")

	// Feed listing pages.
	m.NameHandleFunc("/feeds", h.showFeedsPage, "feeds")
	m.NameHandleFunc("POST /feeds/refresh", h.refreshAllFeeds, "refreshAllFeeds")

	// Individual feed pages.
	m.NameHandleFunc("POST /feed/{feedID}/refresh", h.refreshFeed, "refreshFeed")
	m.NameHandleFunc("/feed/{feedID}/edit", h.showEditFeedPage, "editFeed")
	m.NameHandleFunc("/feed/{feedID}/remove", h.removeFeed, "removeFeed")
	m.NameHandleFunc("/feed/{feedID}/update", h.updateFeed, "updateFeed")
	m.NameHandleFunc("/feed/{feedID}/entries", h.showFeedEntriesPage,
		"feedEntries")
	m.NameHandleFunc("/feed/{feedID}/entries/all", h.showFeedEntriesAllPage,
		"feedEntriesAll")
	m.NameHandleFunc("POST /feed/{feedID}/mark-all-as-read", h.markFeedAsRead,
		"markFeedAsRead")

	m.NameHandleFunc("GET /feed/{feedID}/authors/{authorName}",
		h.showAuthorEntries, "authorEntries")
	m.NameHandleFunc("GET /feed/{feedID}/authors/{authorName}/all",
		h.showAuthorEntriesAll, "authorEntriesAll")

	m.NameHandleFunc("GET /feed/{feedID}/tags/{tagName}", h.showTagEntries,
		"tagEntries")
	m.NameHandleFunc("GET /feed/{feedID}/tags/{tagName}/all",
		h.showTagEntriesAll, "tagEntriesAll")

	// Category pages.
	m.NameHandleFunc("/categories", h.showCategoryListPage, "categories")
	m.NameHandleFunc("/category/create", h.showCreateCategoryPage,
		"createCategory")
	m.NameHandleFunc("/category/save", h.saveCategory, "saveCategory")
	m.NameHandleFunc("/category/{categoryID}/feeds", h.showCategoryFeedsPage,
		"categoryFeeds")
	m.NameHandleFunc("POST /category/{categoryID}/feed/{feedID}/mark-all-as-read",
		h.markFeedAsRead, "markCategoryFeedAsRead")
	m.NameHandleFunc("/category/{categoryID}/feed/{feedID}/remove",
		h.removeCategoryFeed, "removeCategoryFeed")
	m.NameHandleFunc("POST /category/{categoryID}/feeds/refresh",
		h.refreshCategoryFeedsPage, "refreshCategoryFeedsPage")
	m.NameHandleFunc("/category/{categoryID}/entries", h.showCategoryEntriesPage,
		"categoryEntries")
	m.NameHandleFunc("POST /category/{categoryID}/entries/refresh",
		h.refreshCategoryEntriesPage, "refreshCategoryEntriesPage")
	m.NameHandleFunc("/category/{categoryID}/entries/all",
		h.showCategoryEntriesAllPage, "categoryEntriesAll")
	m.NameHandleFunc("/category/{categoryID}/entries/starred",
		h.showCategoryEntriesStarredPage, "categoryEntriesStarred")
	m.NameHandleFunc("/category/{categoryID}/edit", h.showEditCategoryPage,
		"editCategory")
	m.NameHandleFunc("/category/{categoryID}/update", h.updateCategory,
		"updateCategory")
	m.NameHandleFunc("/category/{categoryID}/remove", h.removeCategory,
		"removeCategory")
	m.NameHandleFunc("POST /category/{categoryID}/mark-all-as-read",
		h.markCategoryAsRead, "markCategoryAsRead")

	// User pages.
	m.NameHandleFunc("/users", h.showUsersPage, "users")
	m.NameHandleFunc("/user/css/{hash}", h.userStylesheet, "userStylesheet")
	m.NameHandleFunc("/user/js/{hash}", h.userJavascript, "userJavascript")
	m.NameHandleFunc("/user/create", h.showCreateUserPage, "createUser")
	m.NameHandleFunc("/user/save", h.saveUser, "saveUser")
	m.NameHandleFunc("/users/{userID}/edit", h.showEditUserPage, "editUser")
	m.NameHandleFunc("/users/{userID}/update", h.updateUser, "updateUser")
	m.NameHandleFunc("/users/{userID}/remove", h.removeUser, "removeUser")

	// Settings pages.
	m.NameHandleFunc("GET /settings", h.showSettingsPage, "settings")
	m.NameHandleFunc("POST /settings", h.updateSettings, "updateSettings")
	m.NameHandleFunc("GET /integrations", h.showIntegrationPage, "integrations")
	m.NameHandleFunc("POST /integration", h.updateIntegration,
		"updateIntegration")
	m.NameHandleFunc("/about", h.showAboutPage, "about")

	// Session pages.
	m.NameHandleFunc("/sessions", h.showSessionsPage, "sessions")
	m.NameHandleFunc("/sessions/{sessionID}/remove", h.removeSession,
		"removeSession")

	// API Keys pages.
	if config.HasAPI() {
		m.NameHandleFunc("/keys", h.showAPIKeysPage, "apiKeys")
		m.NameHandleFunc("/keys/{keyID}/delete", h.deleteAPIKey, "deleteAPIKey")
		m.NameHandleFunc("/keys/create", h.showCreateAPIKeyPage, "createAPIKey")
		m.NameHandleFunc("/keys/save", h.saveAPIKey, "saveAPIKey")
	}

	// OPML pages.
	m.NameHandleFunc("/export", h.exportFeeds, "export")
	m.NameHandleFunc("/import", h.showImportPage, "import")
	m.NameHandleFunc("/upload", h.uploadOPML, "uploadOPML")
	m.NameHandleFunc("/fetch", h.fetchOPML, "fetchOPML")

	// OAuth2 flow.
	if config.OAuth2Provider() != "" {
		m.NameHandleFunc("POST /oauth2/unlink/{provider}", h.oauth2Unlink,
			"oauth2Unlink")
	}

	if config.WebAuthn() {
		// WebAuthn flow
		m.NameHandleFunc("/webauthn/register/begin",
			response.JSON(h.beginRegistration), "webauthnRegisterBegin")
		m.NameHandleFunc("/webauthn/register/finish",
			response.JSON(h.finishRegistration), "webauthnRegisterFinish")
		m.NameHandleFunc("/webauthn/{credentialHandle}/rename", h.renameCredential,
			"webauthnRename")
		m.NameHandleFunc("/webauthn/{credentialHandle}/save", h.saveCredential,
			"webauthnSave")
	}
}

func robotsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	_, err := w.Write([]byte("User-agent: *\nDisallow: /"))
	if err != nil {
		logging.FromContext(r.Context()).
			Error(http.StatusText(http.StatusInternalServerError),
				slog.Any("error", err),
				slog.String("client_ip", request.ClientIP(r)),
				slog.GroupAttrs("request",
					slog.String("method", r.Method),
					slog.String("uri", r.URL.EscapedPath()),
					slog.String("user_agent", r.UserAgent())),
				slog.GroupAttrs("response",
					slog.Int("status_code", http.StatusInternalServerError)))
	}
}

type redirectResponse struct {
	URL string `json:"url"`
}

func (h *handler) redirect(w http.ResponseWriter, r *http.Request,
	name string, args ...any,
) {
	location := route.Path(h.router, name, args...)
	log := logging.FromContext(r.Context()).With(
		slog.String("location", location))

	if boosted := r.Header.Get("HX-Boosted"); boosted != "" {
		log.Debug("redirect using HX-Location", slog.String("hx-boosted", boosted))
		w.Header().Set("HX-Location", location)
		response.NoContent(w, r)
		return
	}

	if accept := r.Header.Get("Accept"); accept != "application/json" {
		log.Debug("redirect using HTTP redirect", slog.String("accept", accept))
		response.Redirect(w, r, location)
		return
	}

	log.Debug("redirect using JSON payload")
	response.MarshalJSON(w, r, &redirectResponse{URL: location})
}

func (h *handler) sessionData(r *http.Request) (*model.SessionData, error) {
	if s := request.Session(r); s != nil {
		return s.Data, nil
	}

	d, err := sessionDataFromCookie(r, h.secureCookie)
	if err != nil {
		return nil, fmt.Errorf("ui: load session data from cookie: %w", err)
	} else if d == nil {
		return nil, errors.New("session data cookie not found")
	}
	return d, nil
}

func sessionDataFromCookie(r *http.Request,
	secureCookie *securecookie.SecureCookie,
) (*model.SessionData, error) {
	plaintext := request.CookieValue(r, cookie.CookieSessionData)
	if plaintext == "" {
		return nil, nil
	}

	b, err := secureCookie.DecryptCookie(plaintext)
	if err != nil {
		return nil, fmt.Errorf("ui: decrypt session data cookie: %w", err)
	}

	data := new(model.SessionData)
	if err := json.Unmarshal(b, data); err != nil {
		return nil, fmt.Errorf("ui: unmarshal session data cookie: %w", err)
	}
	return data, nil
}

func setSessionDataCookie(w http.ResponseWriter,
	secureCookie *securecookie.SecureCookie, data *model.SessionData,
) error {
	b, err := json.Marshal(&data)
	if err != nil {
		return fmt.Errorf("ui: marshal session data cookie: %w", err)
	}

	encrypted, err := secureCookie.EncryptCookie(b)
	if err != nil {
		return fmt.Errorf("ui: encrypt session data cookie: %w", err)
	}

	http.SetCookie(w, cookie.NewSessionData(encrypted))
	return nil
}
