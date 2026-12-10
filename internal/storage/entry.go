// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
)

// CountAllEntries returns the number of entries for each status in the
// database.
func (self *Storage) CountAllEntries(ctx context.Context) (map[string]int64,
	error,
) {
	rows, _ := self.db.Query(ctx,
		`SELECT status, count(*) AS count FROM entries GROUP BY status`)

	const total = "total"
	results := map[string]int64{
		model.EntryStatusUnread:  0,
		model.EntryStatusRead:    0,
		model.EntryStatusRemoved: 0,
		total:                    0,
	}

	type statusCount struct {
		Status string
		Count  int64
	}

	counts, err := pgx.CollectRows(rows, pgx.RowToStructByName[statusCount])
	if err != nil {
		return nil, fmt.Errorf("storage: count entries by status: %w", err)
	}

	for _, s := range counts {
		results[s.Status] = s.Count
		results[total] += s.Count
	}
	return results, nil
}

// CountUnreadEntries returns the number of unread entries.
func (self *Storage) CountUnreadEntries(ctx context.Context, userID int64) int {
	builder := self.NewEntryQueryBuilder(userID).
		WithStatus(model.EntryStatusUnread).
		WithGloballyVisible()

	n, err := builder.CountEntries(ctx)
	if err != nil {
		logging.FromContext(ctx).Error("Unable to count unread entries",
			slog.Int64("user_id", userID), slog.Any("error", err))
		return 0
	}
	return n
}

// UpdateEntryTitleAndContent updates entry title and content.
func (self *Storage) UpdateEntryTitleAndContent(ctx context.Context,
	entry *model.Entry,
) error {
	_, err := self.db.Exec(ctx, `
UPDATE entries
   SET title = $1,
       content = $2,
       reading_time = $3
 WHERE id = $4 AND user_id = $5`,
		entry.Title,
		entry.Content,
		entry.ReadingTime,
		entry.ID, entry.UserID)
	if err != nil {
		return fmt.Errorf(`store: unable to update entry #%d: %w`, entry.ID, err)
	}
	return nil
}

func (self *Storage) GetReadTime(ctx context.Context, feedID int64,
	entryHash string,
) int {
	// Note: This query uses entries_feed_id_hash_key index
	rows, _ := self.db.Query(ctx,
		`SELECT reading_time FROM entries WHERE feed_id=$1 AND hash=$2`,
		feedID, entryHash)

	readingTime, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
	if err != nil {
		logging.FromContext(ctx).Error("store: unable to fetch entry reading_time",
			slog.Int64("feed_id", feedID),
			slog.String("hash", entryHash),
			slog.Any("error", err))
		return 0
	}
	return readingTime
}

// StoreFeedEntries updates feed entries while refreshing a feed.
func (self *Storage) StoreFeedEntries(ctx context.Context, userID, feedID int64,
	entries model.Entries, forceUpdate bool,
) (*model.FeedRefreshed, error) {
	if len(entries) == 0 {
		return model.NewFeedRefreshed(), nil
	}

	var refreshed *model.FeedRefreshed
	err := pgx.BeginFunc(ctx, self.db, func(tx pgx.Tx) (err error) {
		refreshed, err = self.refreshEntries(ctx, tx, userID, feedID, entries,
			forceUpdate)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("unable refresh feed(#%d) entries: %w", feedID, err)
	}
	return refreshed, nil
}

func (self *Storage) refreshEntries(ctx context.Context, tx pgx.Tx, userID,
	feedID int64, entries model.Entries, force bool,
) (*model.FeedRefreshed, error) {
	refreshed, err := self.knownEntries(ctx, tx, userID, feedID, entries, force)
	if err != nil {
		return nil, err
	}

	if err = self.updateEntries(ctx, tx, refreshed.Updated); err != nil {
		return refreshed, err
	}
	return refreshed, self.createEntries(ctx, tx, refreshed.Created)
}

func (self *Storage) knownEntries(ctx context.Context, tx pgx.Tx, userID,
	feedID int64, entries model.Entries, force bool,
) (*model.FeedRefreshed, error) {
	hashes := entries.RefreshFeed(userID, feedID)
	published, err := self.publishedEntries(ctx, tx, userID, hashes)
	if err != nil {
		return nil, err
	}

	refreshed := model.NewFeedRefreshed().WithForceUpdate(force).
		Append(feedID, entries, published)

	if dd := self.DedupEntries(); dd != nil {
		dd.Filter(userID, refreshed)
	}
	return refreshed, nil
}

func (self *Storage) publishedEntries(ctx context.Context, tx pgx.Tx,
	userID int64, hashes []string,
) ([]model.Entry, error) {
	if len(hashes) == 0 {
		return nil, nil
	}

	rows, _ := tx.Query(ctx, `
SELECT feed_id, status, hash, published_at
  FROM entries
 WHERE user_id = $1 AND hash = ANY($2)`, userID, hashes)

	var feedID int64
	var status, hash string
	var published time.Time
	scans := []any{&feedID, &status, &hash, &published}
	entries := make([]model.Entry, 0, len(hashes))

	_, err := pgx.ForEachRow(rows, scans, func() error {
		entry := model.Entry{
			FeedID: feedID,
			Status: status,
			Hash:   hash,
			Date:   published,
		}
		entry.MarkStored()
		entries = append(entries, entry)
		return nil
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf(
			"storage: check published entries for user=%v hashes=%v: %w",
			userID, len(hashes), err)
	}
	return entries, nil
}

func (self *Storage) updateEntries(ctx context.Context, tx pgx.Tx,
	entries model.Entries,
) error {
	if len(entries) == 0 {
		return nil
	}

	var batch pgx.Batch
	for _, e := range entries {
		self.queueUpdateEntry(&batch, e)
	}

	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return fmt.Errorf("storage: batch update entries(%d): %w",
			len(entries), err)
	}
	return nil
}

func (self *Storage) queueUpdateEntry(batch *pgx.Batch, e *model.Entry) {
	args := append(make([]any, 0, 14),
		e.UserID, e.FeedID, e.Hash,
		e.Title,
		e.URL,
		e.CommentsURL,
		e.Content,
		e.Author,
		e.ReadingTime,
		e.Tags,
		e.Date,
		e.Status,
		&e.Extra)

	withStarred := func() string {
		if !e.Imported() {
			return ""
		}
		args = append(args, e.Starred)
		return ", starred = $" + strconv.Itoa(len(args))
	}

	query := `
UPDATE entries
   SET title = $4,
       url = $5,
       comments_url = $6,
       content = $7,
       author = $8,
       reading_time = $9,
       tags = $10,
       changed_at = now(),
       published_at = $11,
       status = $12,
       extra = $13` + withStarred() + `
 WHERE user_id = $1 AND feed_id = $2 AND hash = $3
RETURNING id, changed_at`

	batch.Queue(query, args...).QueryRow(func(row pgx.Row) error {
		err := row.Scan(&e.ID, &e.ChangedAt)
		if err != nil {
			return fmt.Errorf("queued update entry %q (feed #%d): %w",
				e.URL, e.FeedID, err)
		}
		return nil
	})
}

func (self *Storage) createEntries(ctx context.Context, tx pgx.Tx,
	entries model.Entries,
) error {
	switch len(entries) {
	case 0:
		return nil
	case 1, 2:
		return self.batchCreateEntries(ctx, tx, entries)
	}

	byHash := make(map[string]*model.Entry, len(entries))
	hashes := make([]string, len(entries))
	now := time.Now()

	_, err := tx.CopyFrom(ctx, pgx.Identifier{"entries"},
		[]string{
			"status",
			"title",
			"hash",
			"url",
			"comments_url",
			"published_at",
			"content",
			"author",
			"user_id",
			"feed_id",
			"starred",
			"reading_time",
			"tags",
			"changed_at",
			"extra",
		},
		pgx.CopyFromSlice(len(entries), func(i int) ([]any, error) {
			e := entries[i]
			byHash[e.Hash] = e
			hashes[i] = e.Hash
			return []any{
				e.Status,
				e.Title,
				e.Hash,
				e.URL,
				e.CommentsURL,
				e.Date,
				e.Content,
				e.Author,
				e.UserID,
				e.FeedID,
				e.Starred,
				e.ReadingTime,
				e.Tags,
				now,
				&e.Extra,
			}, nil
		}))
	if err != nil {
		return fmt.Errorf("storage: copy from entries: %w", err)
	}

	feedID := entries[0].FeedID
	rows, _ := tx.Query(ctx, `
SELECT id, hash, created_at, changed_at
  FROM entries
 WHERE feed_id = $1 AND hash = ANY($2)`, feedID, hashes)

	var id int64
	var hash string
	var createdAt, changedAt time.Time
	scans := []any{&id, &hash, &createdAt, &changedAt}

	_, err = pgx.ForEachRow(rows, scans, func() error {
		e := byHash[hash]
		e.ID = id
		e.CreatedAt = createdAt
		e.ChangedAt = changedAt
		e.MarkStored()
		return nil
	})
	if err != nil {
		return fmt.Errorf("storage: returned entries: %w", err)
	}
	return nil
}

func (self *Storage) batchCreateEntries(ctx context.Context, tx pgx.Tx,
	entries model.Entries,
) error {
	var batch pgx.Batch
	for _, e := range entries {
		self.queueCreateEntry(&batch, e)
	}

	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return fmt.Errorf("storage: batch create entries(%d): %w",
			len(entries), err)
	}
	return nil
}

func (self *Storage) queueCreateEntry(batch *pgx.Batch, e *model.Entry) {
	batch.Queue(`
INSERT INTO entries (
  status,
  title,
  hash,
  url,
  comments_url,
  published_at,
  content,
  author,
  user_id,
  feed_id,
  reading_time,
  tags,
  extra,
  starred,
  changed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, now())
RETURNING id, created_at, changed_at`,
		e.Status,
		e.Title,
		e.Hash,
		e.URL,
		e.CommentsURL,
		e.Date,
		e.Content,
		e.Author,
		e.UserID,
		e.FeedID,
		e.ReadingTime,
		e.Tags,
		&e.Extra,
		e.Starred,
	).QueryRow(func(row pgx.Row) error {
		err := row.Scan(&e.ID, &e.CreatedAt, &e.ChangedAt)
		if err != nil {
			return fmt.Errorf("queued create entry %q (feed #%d): %w",
				e.URL, e.FeedID, err)
		}
		e.MarkStored()
		return nil
	})
}

// DeleteUnknownEntries deletes from the database entries marked as "removed"
// and not visible anymore in the feed.
func (self *Storage) DeleteUnknownEntries(ctx context.Context, feedID int64,
	keepHashes []string,
) (int, error) {
	var result pgconn.CommandTag
	var err error
	if len(keepHashes) == 0 {
		result, err = self.db.Exec(ctx,
			`DELETE FROM entries WHERE feed_id = $1 AND status = $2`,
			feedID, model.EntryStatusRemoved)
	} else {
		result, err = self.db.Exec(ctx, `
DELETE FROM entries
 WHERE feed_id = $1 AND status = $2 AND NOT (hash = ANY($3))`,
			feedID, model.EntryStatusRemoved, keepHashes)
	}
	if err != nil {
		return 0, fmt.Errorf("storage: delete unknown entries: %w", err)
	}
	return int(result.RowsAffected()), nil
}

// ArchiveEntries changes the status of entries to "removed" after the given
// number of days and clears the content fields, keeping only their metadata.
func (self *Storage) ArchiveEntries(ctx context.Context, status string,
	days, limit int,
) (int64, error) {
	if days < 0 || limit <= 0 {
		return 0, nil
	}

	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET status       = $1,
       title        = '',
       url          = '',
       author       = NULL,
       content      = NULL,
       comments_url = NULL,
       tags         = NULL,
       extra        = '{}'
 WHERE id IN (
   SELECT id
     FROM entries
    WHERE status = $2
          AND changed_at < now () - $3::interval
          AND starred IS FALSE
    ORDER BY changed_at ASC
    FOR UPDATE SKIP LOCKED
    LIMIT $4
 )`,
		model.EntryStatusRemoved, status,
		strconv.FormatInt(int64(days), 10)+" days", limit)
	if err != nil {
		return 0, fmt.Errorf(`store: unable to archive %s entries: %w`,
			status, err)
	}
	return result.RowsAffected(), nil
}

// SetEntriesStatus update the status of the given list of entries.
func (self *Storage) SetEntriesStatus(ctx context.Context, userID int64,
	entryIDs []int64, status string,
) error {
	_, err := self.db.Exec(ctx, `
UPDATE entries
   SET status = $1, changed_at = now()
 WHERE user_id = $2 AND id = ANY($3) AND status <> $4`,
		status, userID, entryIDs, model.EntryStatusRemoved)
	if err != nil {
		return fmt.Errorf(`store: unable to update entries statuses %v: %w`,
			entryIDs, err)
	}
	return nil
}

func (self *Storage) SetEntriesStatusCount(ctx context.Context, userID int64,
	entryIDs []int64, status string,
) (int, error) {
	rows, _ := self.db.Query(ctx, `
WITH updated AS (
  UPDATE entries
     SET status = $1, changed_at = now()
   WHERE user_id = $2 AND id = ANY($3) AND status <> $4
   RETURNING feed_id
)
SELECT count(*)
  FROM updated u
		   JOIN feeds f ON f.id = u.feed_id
		   JOIN categories c ON c.id = f.category_id
 WHERE NOT f.hide_globally AND NOT c.hide_globally`,
		status, userID, entryIDs, model.EntryStatusRemoved)

	visible, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
	if err != nil {
		return 0, fmt.Errorf(
			"storage: unable update entries statuses and count visible %v: %w",
			entryIDs, err)
	}
	return visible, nil
}

// SetEntriesBookmarkedState updates the bookmarked state for the given list of
// entries.
func (self *Storage) SetEntriesBookmarkedState(ctx context.Context, userID int64,
	entryIDs []int64, starred bool,
) error {
	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET starred=$1, changed_at=now()
 WHERE user_id=$2 AND id=ANY($3)`,
		starred, userID, entryIDs)
	if err != nil {
		return fmt.Errorf(`store: unable to update the bookmarked state %v: %w`,
			entryIDs, err)
	}

	if result.RowsAffected() == 0 {
		return errors.New(`store: nothing has been updated`)
	}
	return nil
}

// ToggleBookmark toggles entry bookmark value.
func (self *Storage) ToggleBookmark(ctx context.Context, userID, entryID int64,
) (int64, error) {
	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET starred = NOT starred, changed_at=now()
 WHERE user_id=$1 AND id=$2`,
		userID, entryID)
	if err != nil {
		return 0, fmt.Errorf(
			`store: unable to toggle bookmark flag for entry #%d: %w`, entryID, err)
	}
	return result.RowsAffected(), nil
}

// FlushHistory changes all entries with the status "read" to "removed".
func (self *Storage) FlushHistory(ctx context.Context, userID int64) error {
	_, err := self.db.Exec(ctx, `
UPDATE entries
   SET status = $1, changed_at = now()
 WHERE user_id = $2 AND status = $3 AND starred IS FALSE`,
		model.EntryStatusRemoved, userID, model.EntryStatusRead)
	if err != nil {
		return fmt.Errorf(`store: unable to flush history: %w`, err)
	}
	return nil
}

// MarkAllAsRead updates all user entries to the read status.
func (self *Storage) MarkAllAsRead(ctx context.Context, userID int64) error {
	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET status=$1, changed_at=now()
 WHERE user_id=$2 AND status=$3`,
		model.EntryStatusRead, userID, model.EntryStatusUnread)
	if err != nil {
		return fmt.Errorf(`store: unable to mark all entries as read: %w`, err)
	}

	logging.FromContext(ctx).Debug("Marked all entries as read",
		slog.Int64("user_id", userID),
		slog.Int64("nb_entries", result.RowsAffected()))
	return nil
}

// MarkAllAsReadBeforeDate updates all user entries to the read status before
// the given date.
func (self *Storage) MarkAllAsReadBeforeDate(ctx context.Context, userID int64,
	before time.Time,
) error {
	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET status=$1, changed_at=now()
 WHERE user_id=$2 AND status=$3 AND published_at < $4`,
		model.EntryStatusRead, userID, model.EntryStatusUnread, before)
	if err != nil {
		return fmt.Errorf(
			"store: unable to mark all entries as read before %s: %w",
			before.Format(time.RFC3339), err)
	}

	slog.Debug("Marked all entries as read before date",
		slog.Int64("user_id", userID),
		slog.Int64("nb_entries", result.RowsAffected()),
		slog.String("before", before.Format(time.RFC3339)))
	return nil
}

// MarkGloballyVisibleFeedsAsRead updates all user entries to the read status.
// MarkGloballyVisibleFeedsAsRead marks as read the unread entries that are
// visible in the global unread view, i.e. those belonging to a feed and a
// category that are both not hidden globally.
func (self *Storage) MarkGloballyVisibleFeedsAsRead(ctx context.Context,
	userID int64,
) error {
	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET status = $1, changed_at = now()
  FROM feeds JOIN categories ON (categories.id = feeds.category_id)
 WHERE
   entries.feed_id = feeds.id
   AND entries.user_id = $2
   AND entries.status = $3
   AND feeds.hide_globally IS FALSE
   AND categories.hide_globally IS FALSE`,
		model.EntryStatusRead, userID, model.EntryStatusUnread)
	if err != nil {
		return fmt.Errorf(
			`store: unable to mark globally visible feeds as read: %w`, err)
	}

	logging.FromContext(ctx).Debug(
		"Marked globally visible feed entries as read",
		slog.Int64("user_id", userID),
		slog.Int64("nb_entries", result.RowsAffected()))
	return nil
}

// MarkFeedAsRead updates all feed entries to the read status.
func (self *Storage) MarkFeedAsRead(ctx context.Context, userID, feedID int64,
	before time.Time,
) (bool, error) {
	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET status=$1, changed_at=now()
 WHERE user_id=$2 AND feed_id=$3 AND status=$4 AND published_at < $5`,
		model.EntryStatusRead, userID, feedID, model.EntryStatusUnread, before)
	if err != nil {
		return false, fmt.Errorf(
			"storage: unable to mark feed entries as read: %w", err)
	}

	logging.FromContext(ctx).Debug("Marked feed entries as read",
		slog.Int64("user_id", userID),
		slog.Int64("feed_id", feedID),
		slog.Int64("nb_entries", result.RowsAffected()),
		slog.String("before", before.Format(time.RFC3339)))
	return result.RowsAffected() != 0, nil
}

// MarkCategoryAsRead updates all category entries to the read status.
func (self *Storage) MarkCategoryAsRead(ctx context.Context, userID,
	categoryID int64, before time.Time,
) (bool, error) {
	result, err := self.db.Exec(ctx, `
UPDATE entries
   SET status=$1, changed_at=now()
  FROM feeds
 WHERE feed_id=feeds.id AND feeds.user_id=$2 AND status=$3 AND published_at < $4
       AND feeds.category_id=$5`,
		model.EntryStatusRead, userID, model.EntryStatusUnread, before, categoryID)
	if err != nil {
		return false, fmt.Errorf(
			"storage: unable to mark category entries as read: %w", err)
	}

	logging.FromContext(ctx).Debug("Marked category entries as read",
		slog.Int64("user_id", userID),
		slog.Int64("category_id", categoryID),
		slog.Int64("nb_entries", result.RowsAffected()),
		slog.String("before", before.Format(time.RFC3339)))
	return result.RowsAffected() != 0, nil
}

func (self *Storage) KnownEntryHashes(ctx context.Context, feedID int64,
	hashes []string,
) ([]model.Entry, error) {
	if len(hashes) == 0 {
		return nil, nil
	}

	rows, _ := self.db.Query(ctx, `
SELECT hash, published_at
  FROM entries WHERE feed_id = $1 AND hash = ANY($2)`,
		feedID, hashes)

	var hash string
	var published time.Time
	scans := []any{&hash, &published}
	entries := make([]model.Entry, 0, len(hashes))

	_, err := pgx.ForEachRow(rows, scans, func() error {
		entries = append(entries, model.Entry{Hash: hash, Date: published})
		return nil
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf(
			"storage: check entries exist: feed=%v hashes=%v: %w",
			feedID, len(hashes), err)
	}
	return entries, nil
}
