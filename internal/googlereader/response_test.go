// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package googlereader

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoginResponseString(t *testing.T) {
	result := loginResponse{SID: "user/sid", LSID: "user/lsid", Auth: "user/auth"}.String()
	const expected = "SID=user/sid\nLSID=user/lsid\nAuth=user/auth\n"
	assert.Equal(t, expected, result, "Unexpected login response")
}

func TestSendUnauthorizedResponse(t *testing.T) {
	recorder := httptest.NewRecorder()
	sendUnauthorizedResponse(recorder, httptest.NewRequest(http.MethodGet, "/reader/api/0/user-info", nil))

	assert.Equal(t, http.StatusUnauthorized, recorder.Code,
		"Unexpected status code")
	assert.Equal(t, "true", recorder.Header().Get("X-Reader-Google-Bad-Token"),
		"Unexpected X-Reader-Google-Bad-Token header")
	assert.Equal(t, "text/plain; charset=utf-8",
		recorder.Header().Get("Content-Type"), "Unexpected Content-Type header")
	assert.Equal(t, "Unauthorized", recorder.Body.String(), "Unexpected body")
}
