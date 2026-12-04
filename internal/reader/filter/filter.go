// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package filter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/logging"
	"miniflux.app/v2/internal/model"
)

// ErrInvalidDatePattern is returned when an EntryDate rule value cannot be parsed.
var ErrInvalidDatePattern = errors.New("filter: invalid date pattern")

func DeleteEntries(ctx context.Context, user *model.User, feed *model.Feed,
	opts ...Option,
) error {
	return NewFeedFilter(user, feed, opts...).DeleteEntries(ctx)
}

type feedFilter struct {
	user *model.User
	feed *model.Feed

	c Config
}

type Config struct {
	skipAge bool
}

func NewFeedFilter(user *model.User, feed *model.Feed, opts ...Option,
) *feedFilter {
	self := &feedFilter{user: user, feed: feed}
	for _, fn := range opts {
		fn(&self.c)
	}
	return self
}

func (self *feedFilter) WithSkipAgedFilter(value bool) *feedFilter {
	self.c.skipAge = value
	return self
}

func (self *feedFilter) DeleteEntries(ctx context.Context) error {
	block, keep, err := self.filterRules()
	if err != nil {
		return fmt.Errorf("reader/filter: feed rules: %w", err)
	}

	log := logging.FromContext(ctx).With(slog.GroupAttrs("feed",
		slog.Int64("id", self.feed.ID),
		slog.String("url", self.feed.FeedURL)))
	block = block.WithLogger(log.With(slog.String("filter_action", "block")))
	keep = keep.WithLogger(log.With(slog.String("filter_action", "allow")))

	maxAge := config.FilterEntryMaxAge()
	seen := makeUniqEntries(self.feed)
	blockAuthors := NewAuthors(self.feed.BlockAuthors()).WithLogger(log)

	del := func(e *model.Entry) bool {
		switch {
		case !self.c.skipAge && entryAged(ctx, e, maxAge):
			self.feed.IncFilteredByAge()
			return true
		case e.Stored():
			self.feed.IncFilteredByStored()
			return true
		case blockAuthors.Match(e) || block.Match(e) || !keep.Allow(e):
			self.feed.IncFilteredByRules()
			if !self.blockMarkRead() {
				return true
			}
			e.KeepImportedStatus(model.EntryStatusRead)
		case !seen.Add(e, log):
			return true
		}
		return false
	}
	self.feed.Entries = slices.DeleteFunc(self.feed.Entries, del)
	return nil
}

func (self *feedFilter) filterRules() (*Filter, *Filter, error) {
	block, err := self.blockRules()
	if err != nil {
		return nil, nil, err
	}

	keep, err := self.keepRules()
	if err != nil {
		return nil, nil, err
	}
	return block, keep, nil
}

func (self *feedFilter) blockRules() (*Filter, error) {
	block, err := NewCombinedFilter(
		self.user.BlockFilterEntryRules,
		self.feed.Category.BlockFilter(),
		self.feed.BlockFilterEntryRules())
	if err != nil {
		return nil, fmt.Errorf(
			"building block filter from sets=user,category,feed: %w", err)
	}
	return block, nil
}

func (self *feedFilter) keepRules() (*Filter, error) {
	keep, err := NewCombinedFilter(
		self.user.KeepFilterEntryRules,
		self.feed.KeepFilterEntryRules())
	if err != nil {
		return nil, fmt.Errorf(
			"building keep filter from sets=user,feed: %w", err)
	}
	return keep, nil
}

func (self *feedFilter) blockMarkRead() bool {
	return config.BlockMarkRead() || self.feed.BlockMarkRead()
}

func MatchDatePattern(pattern string, entryDate time.Time) (bool, error) {
	if pattern == "future" {
		return entryDate.After(time.Now()), nil
	}

	ruleType, inputDate, found := strings.Cut(pattern, ":")
	if !found {
		return false, ErrInvalidDatePattern
	}

	switch strings.ToLower(ruleType) {
	case "before":
		targetDate, err := time.Parse("2006-01-02", inputDate)
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrInvalidDatePattern, err)
		}
		return entryDate.Before(targetDate), nil
	case "after":
		targetDate, err := time.Parse("2006-01-02", inputDate)
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrInvalidDatePattern, err)
		}
		return entryDate.After(targetDate), nil
	case "between":
		d1, d2, found := strings.Cut(inputDate, ",")
		if !found {
			return false, ErrInvalidDatePattern
		}
		startDate, err := time.Parse("2006-01-02", d1)
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrInvalidDatePattern, err)
		}
		endDate, err := time.Parse("2006-01-02", d2)
		if err != nil {
			return false, fmt.Errorf("%w: %w", ErrInvalidDatePattern, err)
		}
		return entryDate.After(startDate) && entryDate.Before(endDate), nil
	case "max-age":
		duration, err := parseDuration(inputDate)
		if err != nil {
			return false, err
		}
		cutoffDate := time.Now().Add(-duration)
		return entryDate.Before(cutoffDate), nil
	}
	return false, nil
}

func parseDuration(duration string) (time.Duration, error) {
	// Handle common duration formats like "30d", "7d", "1h", "1m", etc. Go's
	// time.ParseDuration doesn't support days, so we handle them manually.
	if s, ok := strings.CutSuffix(duration, "d"); ok {
		days, err := strconv.Atoi(s)
		if err != nil {
			return 0, fmt.Errorf("%w: parse days %q: %w", ErrInvalidDatePattern,
				duration, err)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}

	// For other durations (hours, minutes, seconds), use Go's built-in parser.
	d, err := time.ParseDuration(duration)
	if err != nil {
		return 0, fmt.Errorf("%w: parse duration %q: %w", ErrInvalidDatePattern,
			duration, err)
	}
	return d, nil
}
