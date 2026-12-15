package smapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/grafana/synthetic-monitoring-api-go-client/model"
	"github.com/stretchr/testify/require"
)

func TestListTokensPageQuery(t *testing.T) {
	c, got := captureServer(t, "/api/v1/token/list", http.StatusOK, TokenPage{})

	_, err := c.ListTokensPage(testCtx(t), WithPageSize(7), WithCursor("c"), WithDirection(DirectionAfter))
	require.NoError(t, err)
	require.Equal(t, "7", got.Get(paramPageSize))
	require.Equal(t, "c", got.Get("cursor"))
	require.Equal(t, "after", got.Get("direction"))
}

func TestListTokensPageDecodes(t *testing.T) {
	// The server sends times as Unix seconds and the id as a string.
	body := map[string]any{
		"items": []map[string]any{
			{"id": "11111111-1111-1111-1111-111111111111", "created": 1700000000.5, "lastUsed": 1700000100.0},
			{"id": "22222222-2222-2222-2222-222222222222", "created": 1690000000.0, "lastUsed": 0},
		},
		"next_cursor":      "n",
		"prev_cursor":      "",
		"total_count":      2,
		"current_token_id": "11111111-1111-1111-1111-111111111111",
	}

	c, _ := captureServer(t, "/api/v1/token/list", http.StatusOK, body)

	page, err := c.ListTokensPage(testCtx(t))
	require.NoError(t, err)

	require.Equal(t, "n", page.NextCursor)
	require.Equal(t, "11111111-1111-1111-1111-111111111111", page.CurrentTokenID)
	require.NotNil(t, page.TotalCount)
	require.Equal(t, 2, *page.TotalCount)
	require.Len(t, page.Items, 2)

	require.Equal(t, "11111111-1111-1111-1111-111111111111", page.Items[0].ID)
	require.Equal(t, time.Unix(1700000000, 500_000_000).UTC(), page.Items[0].CreatedAt().UTC())
	require.Equal(t, time.Unix(1700000100, 0).UTC(), page.Items[0].LastUsedAt().UTC())
}

func TestTokenInfoNeverUsedIsZeroTime(t *testing.T) {
	require.True(t, model.TokenInfo{ID: "x", Created: 1700000000}.LastUsedAt().IsZero())
}

func TestListTokensPageCurrentTokenAbsent(t *testing.T) {
	// Admin requests are not bound to a token, so the field is missing.
	c, _ := captureServer(t, "/api/v1/token/list", http.StatusOK, map[string]any{"items": []any{}})

	page, err := c.ListTokensPage(testCtx(t))
	require.NoError(t, err)
	require.Empty(t, page.CurrentTokenID)
}

func TestListTokensPageInvalidOptions(t *testing.T) {
	c, got := captureServer(t, "/api/v1/token/list", http.StatusOK, TokenPage{})

	_, err := c.ListTokensPage(testCtx(t), WithDirection(DirectionBefore))
	require.ErrorIs(t, err, ErrInvalidListOptions)
	require.Empty(t, *got)
}

func TestListTokensPageRequiresToken(t *testing.T) {
	c := NewClient("http://127.0.0.1:0", "", http.DefaultClient)

	_, err := c.ListTokensPage(testCtx(t))
	require.ErrorIs(t, err, ErrAuthorizationTokenRequired)
}

func TestListTokensPageHTTPError(t *testing.T) {
	c, _ := captureServer(t, "/api/v1/token/list", http.StatusNotFound, model.ResponseError{Msg: "not found"})

	_, err := c.ListTokensPage(testCtx(t))

	var httpErr *HTTPError
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, http.StatusNotFound, httpErr.Code)
}

func TestTokensIterWalksAllPages(t *testing.T) {
	pages := [][]model.TokenInfo{{{ID: "a"}, {ID: "b"}}, {{ID: "c"}}}
	c, srv := newPagedServer(t, "/api/v1/token/list", pages, 0)

	var ids []string

	for tok, err := range c.TokensIter(testCtx(t), WithPageSize(2)) {
		require.NoError(t, err)

		ids = append(ids, tok.ID)
	}

	require.Equal(t, []string{"a", "b", "c"}, ids)
	require.Len(t, srv.requests(), 2)
}
