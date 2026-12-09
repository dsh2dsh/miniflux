package request

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
)

func JSON[T any](r *http.Request) (T, error) {
	var value T
	err := json.UnmarshalDecode(jsontext.NewDecoder(r.Body), &value)
	if err != nil {
		return value, fmt.Errorf("unmashal request body as JSON: %w", err)
	}
	return value, nil
}
