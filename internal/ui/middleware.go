// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"log/slog"
	"net/http"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/http/cookie"
	"miniflux.app/v2/internal/http/mux"
	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/http/route"
	"miniflux.app/v2/internal/http/securecookie"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/ui/session"
)

var publicSession = model.Session{
	Data: &model.SessionData{
		Language: "en_US",
		Theme:    "system_sans_serif",
	},
}

type middleware struct {
	router       *mux.ServeMux
	store        *storage.Storage
	secureCookie *securecookie.SecureCookie
}

func newMiddleware(router *mux.ServeMux, store *storage.Storage,
	secureCookie *securecookie.SecureCookie,
) *middleware {
	return &middleware{
		router:       router,
		store:        store,
		secureCookie: secureCookie,
	}
}

func (m *middleware) userNoRedirect() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return m.handleUserSession(next, false)
	}
}

func (m *middleware) userWithRedirect() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return m.handleUserSession(next, true)
	}
}

func (m *middleware) handleUserSession(next http.Handler, redirect bool,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		log := logging.FromContext(ctx).With(
			slog.String("url", r.URL.String()))

		user := request.User(r)
		sess := request.Session(r)

		if user == nil || sess == nil {
			if redirect {
				log.Debug(
					"Redirecting to login page because no user session has been found")
				m.redirectToLogin(w, r)
			} else {
				http.Error(w, http.StatusText(http.StatusUnauthorized),
					http.StatusUnauthorized)
			}
			return
		}

		log.Debug("User session found",
			slog.GroupAttrs("user",
				slog.Int64("id", user.ID),
				slog.String("name", user.Username)),
			slog.GroupAttrs("session", slog.String("id", sess.ID)))

		userSession := session.New(m.store, sess)
		ctx = session.With(ctx, userSession)

		ctx = context.WithValue(ctx, request.UserIDContextKey, user.ID)
		ctx = context.WithValue(ctx, request.IsAuthenticatedContextKey, true)
		next.ServeHTTP(w, r.WithContext(ctx))
		userSession.Commit(ctx)
	})
}

func (m *middleware) redirectToLogin(w http.ResponseWriter, r *http.Request) {
	log := logging.FromContext(r.Context())
	redirect := request.URI(r)
	if r.Method == http.MethodGet {
		log.Debug("After login redirect to", slog.String("uri", redirect))
	} else {
		log.Debug("Skip redirect after login, because not GET",
			slog.String("method", r.Method),
			slog.String("uri", redirect))
		redirect = ""
	}

	data := *publicSession.Data
	data.Redirect = redirect

	if err := setSessionDataCookie(w, m.secureCookie, &data); err != nil {
		log.Error("Unable to set login redirect", slog.Any("error", err))
	}
	response.Redirect(w, r, route.Path(m.router, "login"))
}

func (m *middleware) handleAppSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s := request.Session(r); s != nil {
			next.ServeHTTP(w, r)
			return
		}

		ctx := r.Context()
		d, err := sessionDataFromCookie(r, m.secureCookie)
		switch {
		case err != nil:
			logging.FromContext(ctx).Error(
				"unable load session from cookie",
				slog.Any("error", err))
			ctx = request.WithSession(ctx, &publicSession)
		case d != nil:
			ctx = request.WithSession(ctx, &model.Session{Data: d})
		default:
			ctx = request.WithSession(ctx, &publicSession)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *middleware) handleAuthProxy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if request.IsAuthenticated(r) || config.AuthProxyHeader() == "" {
			next.ServeHTTP(w, r)
			return
		}

		remoteIP := request.FindRemoteIP(r)
		if !config.TrustedProxy(remoteIP) {
			logging.FromContext(r.Context()).Warn(
				"[AuthProxy] Peer IP not allowed", slog.String("remote_ip", remoteIP))
			next.ServeHTTP(w, r)
			return
		}

		username := r.Header.Get(config.AuthProxyHeader())
		if username == "" {
			next.ServeHTTP(w, r)
			return
		}

		ctx := r.Context()
		clientIP := request.ClientIP(r)
		log := logging.FromContext(ctx).With(
			slog.String("remote_ip", remoteIP),
			slog.String("client_ip", clientIP),
			slog.String("user_agent", r.UserAgent()),
			slog.String("username", username))

		user, err := m.store.UserByUsername(ctx, username)
		if err != nil {
			response.ServerError(w, r, err)
			return
		}

		if user == nil {
			if !config.IsAuthProxyUserCreationAllowed() {
				log.Debug(
					"[AuthProxy] User doesn't exist and user creation is not allowed")
				response.Forbidden(w, r)
				return
			}

			user, err = m.store.CreateUser(ctx, &model.UserCreationRequest{
				Username: username,
			})
			if err != nil {
				response.ServerError(w, r, err)
				return
			}
		}

		sess, err := m.store.CreateAppSessionForUser(r.Context(), user,
			r.UserAgent(), clientIP)
		if err != nil {
			response.ServerError(w, r, err)
			return
		}

		log.Info("[AuthProxy] User authenticated successfully",
			slog.Int64("user_id", user.ID),
			slog.String("session_id", sess.ID))

		if err := m.store.SetLastLogin(r.Context(), user.ID); err != nil {
			response.ServerError(w, r, err)
			return
		}

		http.SetCookie(w, cookie.NewSession(sess.ID))
		response.Redirect(w, r, route.Path(m.router, user.DefaultHomePage))
	})
}

func (m *middleware) contentSecurityPolicy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := [...]string{
			"HX-Boosted",
			"HX-History-Restore-Request",
			"HX-Request",
		}
		for _, name := range headers {
			if r.Header.Get(name) != "" {
				next.ServeHTTP(w, r)
				return
			}
		}

		var csp contentSecurityPolicy
		w.Header().Set("Content-Security-Policy", csp.Content(request.User(r)))
		next.ServeHTTP(w, request.WithNonce(r, csp.Nonce()))
	})
}
