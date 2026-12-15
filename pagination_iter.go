package smapi

import (
	"context"
	"fmt"
	"iter"

	"github.com/grafana/synthetic-monitoring-agent/pkg/pb/synthetic_monitoring"
	"github.com/grafana/synthetic-monitoring-api-go-client/model"
)

// ChecksIter returns an iterator over every check of the authenticated
// tenant that matches the options, reading one page at a time and following
// Page.NextCursor until there are no more pages.
//
// The options are applied to every page request, so filters and the page size
// stay the same for the whole walk. WithCursor makes the walk start at that
// page. DirectionBefore is not supported, since an iterator only walks
// forward; it yields ErrInvalidListOptions.
//
// Items are yielded as they arrive. If a request fails, the error is yielded
// once, with a zero item, and the iteration ends. Breaking out of the loop
// stops further requests. The context is checked before every request.
//
// The checks are not read as a single snapshot: changes made on the server
// while the iteration runs may or may not be seen.
func (h *Client) ChecksIter(ctx context.Context, opts ...CheckListOption) iter.Seq2[model.Check, error] {
	var p listParams

	for _, o := range opts {
		o.applyCheckList(&p)
	}

	return iterate[model.Check](ctx, h, &p, "/check/list", "sending check list request", "check list request")
}

// ProbesIter is like ChecksIter, for the probes of the authenticated tenant.
func (h *Client) ProbesIter(ctx context.Context, opts ...ListOption) iter.Seq2[synthetic_monitoring.Probe, error] {
	var p listParams

	for _, o := range opts {
		o.applyList(&p)
	}

	return iterate[synthetic_monitoring.Probe](ctx, h, &p, "/probe/list", "sending probe list request", "probe list request")
}

// TokensIter is like ChecksIter, for the access tokens of the authenticated
// tenant, most recently created first.
func (h *Client) TokensIter(ctx context.Context, opts ...ListOption) iter.Seq2[model.TokenInfo, error] {
	var p listParams

	for _, o := range opts {
		o.applyList(&p)
	}

	return iterate[model.TokenInfo](ctx, h, &p, "/token/list", "sending token list request", "token list request")
}

// iterate walks the pages of a list endpoint. start holds the options of the
// iterator and is never modified: every walk works on its own copy, so the
// iterator can be ranged over more than once, or concurrently, and each walk
// begins at the starting cursor.
func iterate[T any](ctx context.Context, h *Client, start *listParams, path, sendAction, validateAction string) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T

		p := new(listParams)
		*p = *start

		if err := h.requireAuthToken(); err != nil {
			yield(zero, err)

			return
		}

		if err := p.validate(); err != nil {
			yield(zero, fmt.Errorf("%s: %w", validateAction, err))

			return
		}

		if p.direction == DirectionBefore {
			yield(zero, fmt.Errorf("%s: %w: iteration only walks forward, direction before is not supported", validateAction, ErrInvalidListOptions))

			return
		}

		for {
			if err := ctx.Err(); err != nil {
				yield(zero, fmt.Errorf("%s: %w", validateAction, err))

				return
			}

			resp, err := h.Get(ctx, path+"?"+p.query().Encode(), true, nil)
			if err != nil {
				yield(zero, fmt.Errorf("%s: %w", sendAction, err))

				return
			}

			var page Page[T]

			if err := ValidateResponse(validateAction, resp, &page); err != nil {
				yield(zero, err)

				return
			}

			for _, item := range page.Items {
				if !yield(item, nil) {
					return
				}
			}

			if page.NextCursor == "" {
				return
			}

			// A server that hands back the cursor it was given would
			// otherwise keep this loop running forever.
			if page.NextCursor == p.cursor {
				yield(zero, fmt.Errorf("%s: %w: next cursor repeats the current cursor", validateAction, ErrUnexpectedResponse))

				return
			}

			p.cursor = page.NextCursor
		}
	}
}

// TokenPage is one page of access tokens.
type TokenPage struct {
	Page[model.TokenInfo]

	// CurrentTokenID is the ID of the token that authenticated the request,
	// so a caller can tell it apart from the others. It is empty when the
	// request is not bound to a token.
	CurrentTokenID string `json:"current_token_id,omitempty"`
}
