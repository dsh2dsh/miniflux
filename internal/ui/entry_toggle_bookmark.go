// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"net/http"

	"miniflux.app/v2/internal/http/request"
	"miniflux.app/v2/internal/http/response"
)

func (h *handler) toggleBookmark(w http.ResponseWriter, r *http.Request,
) (string, error) {
	id := request.RouteInt64Param(r, "entryID")
	n, err := h.store.ToggleBookmark(r.Context(), request.UserID(r), id)
	if err != nil {
		return "", response.WrapServerError(err)
	} else if n == 0 {
		return "", response.ErrNotFound
	}
	return "OK", nil
}
