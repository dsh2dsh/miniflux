// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"context"
	"net/http"

	"miniflux.app/v2/internal/http/response"
	"miniflux.app/v2/internal/model"
)

func (h *handler) showAPIKeysPage(w http.ResponseWriter, r *http.Request) {
	h.renderAPIKeys(w, r, nil)
}

func (h *handler) renderAPIKeys(w http.ResponseWriter, r *http.Request,
	created *model.APIKey,
) {
	v := h.View(r)
	user := v.User()

	var keys []model.APIKey
	v.Go(func(ctx context.Context) (err error) {
		keys, err = h.store.APIKeys(ctx, user.ID)
		return err
	})

	if err := v.Wait(); err != nil {
		response.ServerError(w, r, err)
		return
	}

	if created != nil {
		v.Set("createdAPIKey", created)
	}

	v.Set("menu", "settings").
		Set("apiKeys", keys)
	response.HTML(w, r, v.Render("api_keys"))
}
