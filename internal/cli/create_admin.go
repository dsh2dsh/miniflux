// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"log/slog"

	"github.com/spf13/cobra"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/storage"
	"miniflux.app/v2/internal/validator"
)

var createAdminCmd = cobra.Command{
	Use:   "create-admin",
	Short: "Create an admin user from an interactive terminal",
	Args:  cobra.ExactArgs(0),

	RunE: func(cmd *cobra.Command, args []string) error {
		return withStorage(createAdminUserFromInteractiveTerminal)
	},
}

func createAdminUserFromEnvironmentVariables(ctx context.Context,
	store *storage.Storage,
) error {
	return createAdminUser(ctx, store,
		config.AdminUsername(),
		config.AdminPassword(),
		config.AdminAPIKey())
}

func createAdminUserFromInteractiveTerminal(ctx context.Context,
	store *storage.Storage,
) error {
	username, password := askCredentials()
	return createAdminUser(ctx, store, username, password, "")
}

func createAdminUser(ctx context.Context, store *storage.Storage, username,
	password, token string,
) error {
	userCreationRequest := model.UserCreationRequest{
		Username: username,
		Password: password,
		IsAdmin:  true,
	}

	if store.UserExists(ctx, userCreationRequest.Username) {
		slog.Info("Skipping admin user creation because it already exists",
			slog.String("username", userCreationRequest.Username),
		)
		return nil
	}

	validateErr := validator.ValidateUserCreationWithPassword(ctx, store,
		&userCreationRequest)
	if validateErr != nil {
		return validateErr
	}

	user, err := store.CreateUser(ctx, &userCreationRequest)
	if err != nil {
		return err
	}

	if token != "" {
		_, err := store.AddAPIKey(ctx, user.ID, token,
			"created from ADMIN_API_KEY")
		if err != nil {
			return err
		}
	}

	slog.Info("Created new admin user",
		slog.String("username", user.Username),
		slog.Int64("user_id", user.ID))
	return nil
}
