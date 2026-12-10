// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"net/http"
	"strconv"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/validator"
)

func (h *handler) currentUser(w http.ResponseWriter, r *http.Request,
) (*model.User, error) {
	return request.User(r), nil
}

func (h *handler) createUser(w http.ResponseWriter, r *http.Request,
) (*model.User, error) {
	if !request.IsAdminUser(r) {
		return nil, response.ErrForbidden
	}

	createRequest, err := request.JSON[*model.UserCreationRequest](r)
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}

	ctx := r.Context()
	lerr := validator.ValidateUserCreationWithPassword(ctx, h.store,
		createRequest)
	if lerr != nil {
		return nil, response.WrapBadRequest(lerr)
	}

	user, err := h.store.CreateUser(ctx, createRequest)
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (h *handler) updateUser(w http.ResponseWriter, r *http.Request,
) (*model.User, error) {
	id := request.RouteInt64Param(r, "userID")

	m, err := request.JSON[*model.UserModificationRequest](r)
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}

	ctx := r.Context()
	user, err := h.store.UserByID(ctx, id)
	if err != nil {
		return nil, err
	} else if user == nil {
		return nil, response.ErrNotFound
	}

	if !request.IsAdminUser(r) {
		if user.ID != request.UserID(r) {
			return nil, response.ErrForbidden
		}

		if m.IsAdmin != nil && *m.IsAdmin {
			return nil, response.WrapBadRequest(errors.New(
				"only administrators can change permissions of standard users"))
		}
	}

	if m.Username != nil && *m.Username == user.Username {
		m.Username = nil
	}

	lerr := validator.ValidateUserModification(ctx, h.store, user.ID, m)
	if lerr != nil {
		return nil, response.WrapBadRequest(lerr)
	}

	if err := m.Patch(user); err != nil {
		return nil, response.WrapBadRequest(err)
	}

	if err = h.store.UpdateUser(ctx, user); err != nil {
		return nil, err
	}

	// Write the admin flag only when the request sets it, so other updates cannot
	// revert a role change.
	if m.IsAdmin != nil {
		if err := h.store.SetUserAdmin(ctx, user.ID, *m.IsAdmin); err != nil {
			return nil, err
		}
	}
	return user, nil
}

func (h *handler) markUserAsRead(w http.ResponseWriter, r *http.Request) error {
	id := request.RouteInt64Param(r, "userID")
	if id != request.UserID(r) {
		return response.ErrForbidden
	}

	user := request.User(r)
	if err := h.store.MarkAllAsRead(r.Context(), user.ID); err != nil {
		return err
	}
	return nil
}

func (h *handler) getIntegrationsStatus(w http.ResponseWriter, r *http.Request,
) (*integrationsStatusResponse, error) {
	user := request.User(r)
	return &integrationsStatusResponse{HasIntegrations: user.HasSaveEntry()}, nil
}

func (h *handler) users(w http.ResponseWriter, r *http.Request,
) (model.Users, error) {
	if !request.IsAdminUser(r) {
		return nil, response.ErrForbidden
	}

	users, err := h.store.Users(r.Context())
	if err != nil {
		return nil, err
	}

	users.UseTimezone(request.UserTimezone(r))
	return users, nil
}

func (h *handler) userByID(w http.ResponseWriter, r *http.Request,
) (*model.User, error) {
	if !request.IsAdminUser(r) {
		return nil, response.ErrForbidden
	}

	username := request.RouteStringParam(r, "userID")
	if username == "" {
		return nil, response.ErrNotFound
	}

	userID, err := strconv.ParseInt(username, 10, 64)
	if err != nil {
		return h.userByUsername(w, r, username)
	}

	user, err := h.store.UserByID(r.Context(), userID)
	if err != nil {
		return nil, err
	} else if user == nil {
		return nil, response.ErrNotFound
	}

	user.UseTimezone(request.UserTimezone(r))
	return user, nil
}

func (h *handler) userByUsername(_ http.ResponseWriter, r *http.Request,
	username string,
) (*model.User, error) {
	user, err := h.store.UserByUsername(r.Context(), username)
	if err != nil {
		return nil, err
	} else if user == nil {
		return nil, response.ErrNotFound
	}

	user.UseTimezone(request.UserTimezone(r))
	return user, nil
}

func (h *handler) removeUser(w http.ResponseWriter, r *http.Request) error {
	userID := request.RouteInt64Param(r, "userID")
	if !request.IsAdminUser(r) {
		return response.ErrForbidden
	} else if userID == request.UserID(r) {
		return response.WrapBadRequest(errors.New("you cannot remove yourself"))
	}

	affected, err := h.store.RemoveUser(r.Context(), userID)
	if err != nil {
		return err
	} else if !affected {
		return response.ErrNotFound
	}
	return nil
}

func (h *handler) createUserAPIKey(w http.ResponseWriter, r *http.Request,
) (*model.APIKey, error) {
	if !request.IsAdminUser(r) {
		return nil, response.ErrForbidden
	}

	createRequest, err := request.JSON[*model.APIKeyCreationRequest](r)
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}

	ctx := r.Context()
	userID := request.RouteInt64Param(r, "userID")

	err = validator.ValidateAPIKeyCreation(ctx, h.store, userID, createRequest)
	if err != nil {
		return nil, response.WrapBadRequest(err)
	}

	apiKey, err := h.store.CreateAPIKey(ctx, userID, createRequest.Description)
	if err != nil {
		return nil, err
	}
	return apiKey, nil
}
