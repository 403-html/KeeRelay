// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// Channel selects the release for an update.
type Channel string

// Channels. Latest is the newest version, for example v1.2.3. Edge is the
// latest build of main, and also the tag of its release.
const (
	Latest Channel = "latest"
	Edge   Channel = "edge"
)

// Errors of a channel.
var (
	ErrChannel = errors.New("the channel is latest or edge")
	errNone    = errors.New("there is no version yet. Use -channel edge")
)

// tagPattern keeps other text out of the address of the download.
var tagPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// Tag returns the tag of the release of the channel.
func (source Source) Tag(ctx context.Context, channel Channel) (string, error) {
	switch channel {
	case Edge:
		return string(Edge), nil
	case Latest:
	default:
		return "", ErrChannel
	}
	data, err := source.get(ctx, source.Newest, maxAnswer)
	if errors.Is(err, errNotFound) {
		return "", errNone
	}
	if err != nil {
		return "", err
	}
	var found struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(data, &found); err != nil {
		return "", fmt.Errorf("newest release: %w", err)
	}
	if !tagPattern.MatchString(found.Tag) {
		return "", fmt.Errorf("the newest release has the tag %q, not a version", found.Tag)
	}
	return found.Tag, nil
}
