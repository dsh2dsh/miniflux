// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
)

// ErrLastCategory is returned when removing categories would leave a user
// without any category.
var ErrLastCategory = errors.New(
	"at least 1 category must remain after deletion")

// AnotherCategoryExists checks if another category exists with the same title.
func (self *Storage) AnotherCategoryExists(ctx context.Context, userID,
	categoryID int64, title string,
) bool {
	rows, _ := self.db.Query(ctx, `
SELECT EXISTS (
  SELECT FROM categories
  WHERE user_id=$1 AND id != $2 AND lower(title)=lower($3) LIMIT 1)`,
		userID, categoryID, title)

	result, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool])
	if err != nil {
		logging.FromContext(ctx).Error("failed category lookup",
			slog.Int64("user_id", userID),
			slog.Int64("category_id", categoryID),
			slog.String("title", title),
			slog.Any("error", err))
		return false
	}
	return result
}

// CategoryTitleExists checks if the given category exists into the database.
func (self *Storage) CategoryTitleExists(ctx context.Context, userID int64,
	title string,
) bool {
	rows, _ := self.db.Query(ctx, `
SELECT EXISTS (
  SELECT FROM categories
  WHERE user_id=$1 AND lower(title)=lower($2) LIMIT 1)`,
		userID, title)

	result, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool])
	if err != nil {
		logging.FromContext(ctx).Error("failed category lookup",
			slog.Int64("user_id", userID),
			slog.String("title", title),
			slog.Any("error", err))
		return false
	}
	return result
}

// CategoryIDExists checks if the given category exists into the database.
func (self *Storage) CategoryIDExists(ctx context.Context, userID,
	categoryID int64,
) (bool, error) {
	rows, _ := self.db.Query(ctx, `
SELECT EXISTS (SELECT FROM categories WHERE user_id=$1 AND id=$2)`,
		userID, categoryID)

	result, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool])
	if err != nil {
		return false, fmt.Errorf("storage: failed category lookup: %w", err)
	}
	return result, nil
}

// Category returns a category from the database.
func (self *Storage) Category(ctx context.Context, userID, categoryID int64,
) (*model.Category, error) {
	rows, _ := self.db.Query(ctx, `
SELECT id, user_id, title, hide_globally, extra
  FROM categories
 WHERE user_id = $1 AND id = $2`,
		userID, categoryID)

	category, err := pgx.CollectExactlyOneRow(rows,
		pgx.RowToAddrOfStructByNameLax[model.Category])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch category: %w`, err)
	}
	return category, nil
}

// FirstCategory returns the first category for the given user.
func (self *Storage) FirstCategory(ctx context.Context, userID int64,
) (*model.Category, error) {
	rows, _ := self.db.Query(ctx, `
SELECT id, user_id, title, hide_globally, extra
  FROM categories
 WHERE user_id = $1
 ORDER BY title ASC LIMIT 1`,
		userID)

	category, err := pgx.CollectExactlyOneRow(rows,
		pgx.RowToAddrOfStructByNameLax[model.Category])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch category: %w`, err)
	}
	return category, nil
}

// CategoryByTitle finds a category by its case-insensitive title, preferring an
// exact match.
func (self *Storage) CategoryByTitle(ctx context.Context, userID int64,
	title string,
) (*model.Category, error) {
	rows, _ := self.db.Query(ctx, `
SELECT id, user_id, title, hide_globally, extra
  FROM categories
 WHERE user_id = $1 AND lower(title) = lower($2)
 ORDER BY title = $2 DESC, id ASC LIMIT 1`,
		userID, title)

	category, err := pgx.CollectExactlyOneRow(rows,
		pgx.RowToAddrOfStructByNameLax[model.Category])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch category: %w`, err)
	}
	return category, nil
}

// Categories returns all categories that belongs to the given user.
func (self *Storage) Categories(ctx context.Context, userID int64,
) ([]model.Category, error) {
	rows, _ := self.db.Query(ctx, `
SELECT id, user_id, title, hide_globally, extra
  FROM categories
 WHERE user_id = $1 ORDER BY title ASC`,
		userID)

	categories, err := pgx.CollectRows(rows,
		pgx.RowToStructByNameLax[model.Category])
	if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch category row: %w`, err)
	}
	return categories, nil
}

// CategoriesWithFeedCount returns all categories with the number of feeds.
func (self *Storage) CategoriesWithFeedCount(ctx context.Context, user *model.User,
) ([]model.Category, error) {
	query := `
SELECT c.id, c.user_id, c.title, c.hide_globally, c.extra,
       COALESCE(fc.feed_count, 0) AS feed_count,
       COALESCE(uc.total_unread, 0) AS total_unread
FROM categories c
	LEFT JOIN (
		SELECT category_id, count(*) AS feed_count
			FROM feeds
		 WHERE user_id = $1
		 GROUP BY category_id
	) fc ON fc.category_id = c.id
	LEFT JOIN (
		SELECT f.category_id, count(*) AS total_unread
			FROM entries e INNER JOIN feeds f ON f.id = e.feed_id
		 WHERE e.user_id = $1 AND e.status = $2
		 GROUP BY f.category_id
	) uc ON uc.category_id = c.id
WHERE c.user_id = $1`

	if user.CategoriesSortingOrder == "alphabetical" {
		query += ` ORDER BY c.title ASC`
	} else {
		query += ` ORDER BY COALESCE(uc.total_unread, 0) DESC, c.title ASC`
	}

	rows, _ := self.db.Query(ctx, query, user.ID, model.EntryStatusUnread)
	categories, err := pgx.CollectRows(rows,
		pgx.RowToStructByName[model.Category])
	if err != nil {
		return nil, fmt.Errorf(`store: unable to fetch categories: %w`, err)
	}
	return categories, nil
}

// CreateCategory creates a new category.
func (self *Storage) CreateCategory(ctx context.Context, userID int64,
	request *model.CategoryCreationRequest,
) (*model.Category, error) {
	rows, _ := self.db.Query(ctx, `
INSERT INTO categories (user_id, title, hide_globally)
                VALUES ($1,      $2,    $3)
  RETURNING id, user_id, title, hide_globally`,
		userID, request.Title, request.HideGlobally)

	category, err := pgx.CollectExactlyOneRow(rows,
		pgx.RowToAddrOfStructByNameLax[model.Category])
	if err != nil {
		return nil, fmt.Errorf(
			`store: unable to create category %q for user ID %d: %w`,
			request.Title, userID, err)
	}
	return category, nil
}

// UpdateCategory updates an existing category.
func (self *Storage) UpdateCategory(ctx context.Context, category *model.Category,
) (bool, error) {
	result, err := self.db.Exec(ctx, `
UPDATE categories
   SET title = $3, hide_globally = $4, extra = $5
 WHERE id = $1 AND user_id = $2`,
		category.ID, category.UserID, category.Title, category.HideGlobally,
		&category.Extra)
	if err != nil {
		return false, fmt.Errorf(`store: unable to update category: %w`, err)
	}
	return result.RowsAffected() != 0, nil
}

// RemoveCategory deletes a category.
func (self *Storage) RemoveCategory(ctx context.Context, userID, categoryID int64,
) (bool, error) {
	result, err := self.db.Exec(ctx,
		`DELETE FROM categories WHERE id = $1 AND user_id = $2`,
		categoryID, userID)
	if err != nil {
		return false, fmt.Errorf("storage: unable to remove this category: %w", err)
	}
	return result.RowsAffected() != 0, nil
}

// RemoveAndReplaceCategoriesByName deletes categories with the given titles and
// reassigns affected feeds to the user's first remaining category. It returns
// ErrLastCategory if the deletion would leave the user without any categories.
func (self *Storage) RemoveAndReplaceCategoriesByName(ctx context.Context,
	userid int64, titles []string,
) error {
	err := pgx.BeginFunc(ctx, self.db, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
SELECT count(*) FROM categories WHERE user_id = $1 AND title <> ALL($2)`,
			userid, titles)
		count, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
		if err != nil {
			return fmt.Errorf("retrieve category count: %w", err)
		} else if count < 1 {
			return ErrLastCategory
		}

		_, err = tx.Exec(ctx, `
WITH d_cats AS (
  SELECT id FROM categories WHERE user_id = $1 AND title = ANY($2))
UPDATE feeds SET category_id = (
  SELECT id
	  FROM categories
	 WHERE user_id = $1 AND id NOT IN (SELECT id FROM d_cats)
	 ORDER BY title ASC LIMIT 1)
 WHERE user_id = $1 AND category_id IN (SELECT id FROM d_cats)`,
			userid, titles)
		if err != nil {
			return fmt.Errorf("update categories: %w", err)
		}

		_, err = tx.Exec(ctx,
			`DELETE FROM categories WHERE user_id = $1 AND title = ANY($2)`,
			userid, titles)
		if err != nil {
			return fmt.Errorf("delete categories: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("store: unable to replace categories: %w", err)
	}
	return nil
}
