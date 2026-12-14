package service

import (
	"context"
	"errors"
	"strings"
)

// Comments adds, changes and deletes comments on cards. Reading them is
// (*Cards).Comments.
type Comments struct {
	cards *Cards
	api   CommentsWriteAPI
}

// NewComments returns a Comments service. It finds cards through cards and
// writes through api.
func NewComments(cards *Cards, api CommentsWriteAPI) *Comments {
	return &Comments{cards: cards, api: api}
}

// AddedComment is a comment Add posted: its ID, and the title of the card it
// went on, so a title that matched another card than meant shows.
type AddedComment struct {
	ID, Card string
}

// Add posts a comment on a card. The text is sent as given; empty or
// whitespace-only text is an error.
func (c *Comments) Add(ctx context.Context, ref CardRef, text string) (*AddedComment, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("comment text is empty")
	}
	id, title, err := c.cards.resolveCard(ctx, ref)
	if err != nil {
		return nil, err
	}
	cm, err := c.api.CreateComment(ctx, id, text)
	if err != nil {
		return nil, notFound("card", id, err)
	}
	return &AddedComment{ID: cm.ID, Card: title}, nil
}

// Update replaces the text of a comment, found by its ID. Empty or
// whitespace-only text is an error.
func (c *Comments) Update(ctx context.Context, id, text string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("comment ID is empty")
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("comment text is empty")
	}
	_, err := c.api.UpdateComment(ctx, id, text)
	return notFound("comment", id, err)
}

// Delete deletes a comment, found by its ID.
func (c *Comments) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("comment ID is empty")
	}
	return notFound("comment", id, c.api.DeleteComment(ctx, id))
}
