// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"log/slog"
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/oauth2"
	"miniflux.app/v2/internal/ui/session"
)

func (h *handler) oauth2Redirect(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := logging.FromContext(ctx)

	provider := request.RouteStringParam(r, "provider")
	if provider == "" {
		log.Warn("Invalid or missing OAuth2 provider")
		h.redirect(w, r, "login")
		return
	}

	authProvider, err := getOAuth2Manager(ctx).FindProvider(provider)
	if err != nil {
		log.Error("Unable to initialize OAuth2 provider",
			slog.String("provider", provider),
			slog.Any("error", err))
		h.redirect(w, r, "login")
		return
	}

	auth := oauth2.GenerateAuthorization(authProvider.Config())
	if s := request.Session(r); s != nil {
		r = r.WithContext(request.WithSession(ctx, s))
		session.FromContext(ctx).
			SetOAuth2State(auth.State()).
			SetOAuth2CodeVerifier(auth.CodeVerifier())
		response.Redirect(w, r, auth.RedirectURL())
		return
	}

	data, err := sessionDataFromCookie(r, h.secureCookie)
	switch {
	case err != nil:
		log.Error("OAuth2: Unable load session from cookie",
			slog.Any("error", err))
		fallthrough
	case data == nil:
		data = new(*publicSession.Data)
	}

	data.OAuth2State = auth.State()
	data.OAuth2CodeVerifier = auth.CodeVerifier()

	if err := h.setSessionDataCookie(w, data); err != nil {
		log.Error("Unable to set OAuth2 session cookie", slog.Any("error", err))
		h.redirect(w, r, "login")
		return
	}
	response.Redirect(w, r, auth.RedirectURL())
}

func (h *handler) setSessionDataCookie(w http.ResponseWriter,
	data *model.SessionData,
) error {
	return setSessionDataCookie(w, h.secureCookie, data)
}
