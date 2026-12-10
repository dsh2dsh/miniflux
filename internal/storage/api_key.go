// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"miniflux.app/v2/internal/crypto"
	"miniflux.app/v2/internal/model"
)

// APIKeyExists checks if an API Key with the same description exists.
func (self *Storage) APIKeyExists(ctx context.Context, userID int64,
	description string,
) (bool, error) {
	rows, _ := self.db.Query(ctx, `
SELECT EXISTS (
  SELECT FROM api_keys
  WHERE user_id=$1 AND lower(description)=lower($2) LIMIT 1)`,
		userID, description)

	result, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool])
	if err != nil {
		return false, fmt.Errorf("storage: failed API key lookup: %w", err)
	}
	return result, nil
}

// SetAPIKeyUsedTimestamp updates the last used date of an API Key.
func (self *Storage) SetAPIKeyUsedTimestamp(ctx context.Context, userID int64,
	token string,
) error {
	_, err := self.db.Exec(ctx,
		`UPDATE api_keys SET last_used_at=now() WHERE user_id=$1 and token=$2`,
		userID, crypto.SHA256(token))
	if err != nil {
		return fmt.Errorf(
			`store: unable to update last used date for API key: %w`, err)
	}
	return nil
}

// APIKeys returns all API Keys that belongs to the given user.
func (self *Storage) APIKeys(ctx context.Context, userID int64) ([]model.APIKey,
	error,
) {
	rows, _ := self.db.Query(ctx, `
SELECT id, user_id, description, last_used_at, created_at
  FROM api_keys
 WHERE user_id = $1
 ORDER BY description ASC`,
		userID)

	apiKeys, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[model.APIKey])
	if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch API Keys: %w`, err)
	}
	return apiKeys, nil
}

// CreateAPIKey inserts a new API key.
func (self *Storage) CreateAPIKey(ctx context.Context, userID int64,
	description string,
) (*model.APIKey, error) {
	token := crypto.GenerateRandomStringHex(32)
	return self.AddAPIKey(ctx, userID, token, description)
}

func (self *Storage) AddAPIKey(ctx context.Context, userID int64, token,
	description string,
) (*model.APIKey, error) {
	rows, _ := self.db.Query(ctx, `
INSERT INTO api_keys (user_id, token, description)
              VALUES ($1,      $2,    $3)
RETURNING id, user_id, token, description, last_used_at, created_at`,
		userID, crypto.SHA256(token), description)

	apiKey, err := pgx.CollectExactlyOneRow(rows,
		pgx.RowToAddrOfStructByName[model.APIKey])
	if err != nil {
		return nil, fmt.Errorf(`store: unable to create API Key: %w`, err)
	}

	apiKey.Token = token
	return apiKey, nil
}

// DeleteAPIKey deletes an API Key.
func (self *Storage) DeleteAPIKey(ctx context.Context, userID, keyID int64,
) (bool, error) {
	result, err := self.db.Exec(ctx,
		`DELETE FROM api_keys WHERE id = $1 AND user_id = $2`, keyID, userID)
	if err != nil {
		return false, fmt.Errorf("storage: unable to delete this API Key: %w", err)
	}
	return result.RowsAffected() != 0, nil
}
