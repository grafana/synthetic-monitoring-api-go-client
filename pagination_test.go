package smapi

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/grafana/synthetic-monitoring-agent/pkg/pb/synthetic_monitoring"
	"github.com/grafana/synthetic-monitoring-api-go-client/model"
	"github.com/stretchr/testify/require"
)

// Compile-time guards for the contracts existing consumers (for example the
// Terraform provider) rely on. If one of these stops compiling, a released
// method signature was changed, which is a breaking change.
var (
	_ func(context.Context) ([]model.Check, error)                = (*Client)(nil).ListChecks
	_ func(context.Context) ([]model.CheckWithAlerts, error)      = (*Client)(nil).ListChecksWithAlerts
	_ func(context.Context) ([]synthetic_monitoring.Probe, error) = (*Client)(nil).ListProbes
)

// captureServer registers a handler on path that records the query string of
// the last request and replies with the given body.
func captureServer(t *testing.T, path string, status int, body any) (*Client, *url.Values) {
	t.Helper()

	orgs := orgs()
	tenant := orgs.findTenantByOrg(1000)

	srvURL, mux, cleanup := newTestServer(t)
	t.Cleanup(cleanup)

	got := &url.Values{}

	mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := requireMethod(w, r, http.MethodGet); err != nil {
			return
		}

		if _, err := requireAuth(orgs, w, r, tenant.id); err != nil {
			return
		}

		*got = r.URL.Query()

		writeResponse(w, status, body)
	}))

	return NewClient(srvURL, tenant.token, http.DefaultClient), got
}

func testCtx(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	return ctx
}

func TestListChecksLegacySendsNoQuery(t *testing.T) {
	// The legacy calls must keep returning the bare array, which the server
	// does only when page_size is absent.
	c, got := captureServer(t, "/api/v1/check/list", http.StatusOK, []model.Check{})

	_, err := c.ListChecks(testCtx(t))
	require.NoError(t, err)
	require.Empty(t, *got)
}

func TestListProbesLegacySendsNoQuery(t *testing.T) {
	c, got := captureServer(t, "/api/v1/probe/list", http.StatusOK, []synthetic_monitoring.Probe{})

	_, err := c.ListProbes(testCtx(t))
	require.NoError(t, err)
	require.Empty(t, *got)
}

func TestListChecksPageQuery(t *testing.T) {
	testCases := map[string]struct {
		opts     []CheckListOption
		expected url.Values
	}{
		"default sends a page size": {
			expected: url.Values{paramPageSize: {"50"}},
		},
		"pagination": {
			opts: []CheckListOption{WithPageSize(10), WithCursor("abc"), WithDirection(DirectionBefore)},
			expected: url.Values{
				paramPageSize: {"10"},
				"cursor":      {"abc"},
				"direction":   {"before"},
			},
		},
		"all filters": {
			opts: []CheckListOption{
				WithPageSize(5),
				WithSearch("example.com"),
				WithEnabled(false),
				WithMinFrequency(10 * time.Second),
				WithMaxFrequency(time.Minute),
				WithLabel("env", "prod"),
				WithLabel("team", "sm"),
			},
			expected: url.Values{
				paramPageSize:   {"5"},
				"search":        {"example.com"},
				"enabled":       {"false"},
				"min_frequency": {"10000"},
				"max_frequency": {"60000"},
				"label":         {"env=prod", "team=sm"},
			},
		},
		"values are escaped": {
			opts: []CheckListOption{WithSearch("a&b=c d"), WithLabel("k", "v&x")},
			expected: url.Values{
				paramPageSize: {"50"},
				"search":      {"a&b=c d"},
				"label":       {"k=v&x"},
			},
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			c, got := captureServer(t, "/api/v1/check/list", http.StatusOK, Page[model.Check]{})

			_, err := c.ListChecksPage(testCtx(t), tc.opts...)
			require.NoError(t, err)
			require.Equal(t, tc.expected, *got)
		})
	}
}

func TestListChecksPageDecodes(t *testing.T) {
	zero := 0
	expected := Page[model.Check]{
		Items: []model.Check{
			{Check: synthetic_monitoring.Check{Id: 42, TenantId: 1}},
			{Check: synthetic_monitoring.Check{Id: 43, TenantId: 1}},
		},
		NextCursor: "next",
		PrevCursor: "prev",
		Next:       "/api/v1/check?cursor=next&page_size=2",
		Prev:       "/api/v1/check?cursor=prev&direction=before&page_size=2",
		TotalCount: &zero,
	}

	c, _ := captureServer(t, "/api/v1/check/list", http.StatusOK, expected)

	actual, err := c.ListChecksPage(testCtx(t), WithPageSize(2))
	require.NoError(t, err)
	require.Equal(t, &expected, actual)
}

func TestListChecksPageTotalCountOmitted(t *testing.T) {
	c, _ := captureServer(t, "/api/v1/check/list", http.StatusOK, map[string]any{
		"items":       []model.Check{},
		"next_cursor": "",
		"prev_cursor": "",
	})

	actual, err := c.ListChecksPage(testCtx(t))
	require.NoError(t, err)
	require.Nil(t, actual.TotalCount, "absent total_count must stay distinguishable from 0")
}

func TestListChecksPageInvalidOptions(t *testing.T) {
	tooMany := make([]CheckListOption, 0, 11)
	for range 11 {
		tooMany = append(tooMany, WithLabel("k", "v"))
	}

	testCases := map[string][]CheckListOption{
		"direction before without cursor": {WithDirection(DirectionBefore)},
		"unknown direction":               {WithDirection("sideways")},
		"page size zero":                  {WithPageSize(0)},
		"page size negative":              {WithPageSize(-1)},
		"too many labels":                 tooMany,
		"empty label name":                {WithLabel("", "v")},
		"negative min frequency":          {WithMinFrequency(-time.Second)},
		"min greater than max":            {WithMinFrequency(time.Minute), WithMaxFrequency(time.Second)},
	}

	for name, opts := range testCases {
		t.Run(name, func(t *testing.T) {
			c, got := captureServer(t, "/api/v1/check/list", http.StatusOK, Page[model.Check]{})

			_, err := c.ListChecksPage(testCtx(t), opts...)
			require.ErrorIs(t, err, ErrInvalidListOptions)
			require.Empty(t, *got, "request must not be sent")
		})
	}
}

func TestListChecksPageTenLabelsAllowed(t *testing.T) {
	opts := make([]CheckListOption, 0, 10)
	for range 10 {
		opts = append(opts, WithLabel("k", "v"))
	}

	c, got := captureServer(t, "/api/v1/check/list", http.StatusOK, Page[model.Check]{})

	_, err := c.ListChecksPage(testCtx(t), opts...)
	require.NoError(t, err)
	require.Len(t, (*got)["label"], 10)
}

func TestListChecksPageHTTPError(t *testing.T) {
	c, _ := captureServer(t, "/api/v1/check/list", http.StatusBadRequest, model.ResponseError{Msg: "bad cursor"})

	_, err := c.ListChecksPage(testCtx(t), WithCursor("garbage"))

	var httpErr *HTTPError
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, http.StatusBadRequest, httpErr.Code)
}

func TestListChecksPageRequiresToken(t *testing.T) {
	c := NewClient("http://127.0.0.1:0", "", http.DefaultClient)

	_, err := c.ListChecksPage(context.Background())
	require.ErrorIs(t, err, ErrAuthorizationTokenRequired)
}

func TestListProbesPageQuery(t *testing.T) {
	c, got := captureServer(t, "/api/v1/probe/list", http.StatusOK, Page[synthetic_monitoring.Probe]{})

	_, err := c.ListProbesPage(testCtx(t), WithPageSize(3), WithCursor("c"), WithDirection(DirectionAfter))
	require.NoError(t, err)
	require.Equal(t, url.Values{
		paramPageSize: {"3"},
		"cursor":      {"c"},
		"direction":   {"after"},
	}, *got)
}

func TestListProbesPageDecodes(t *testing.T) {
	expected := Page[synthetic_monitoring.Probe]{
		Items:      []synthetic_monitoring.Probe{{Id: 1, Name: "a"}, {Id: 2, Name: "b"}},
		NextCursor: "n",
	}

	c, _ := captureServer(t, "/api/v1/probe/list", http.StatusOK, expected)

	actual, err := c.ListProbesPage(testCtx(t))
	require.NoError(t, err)
	require.Equal(t, &expected, actual)
}

func TestListProbesPageInvalidOptions(t *testing.T) {
	c, got := captureServer(t, "/api/v1/probe/list", http.StatusOK, Page[synthetic_monitoring.Probe]{})

	_, err := c.ListProbesPage(testCtx(t), WithDirection(DirectionBefore))
	require.ErrorIs(t, err, ErrInvalidListOptions)
	require.Empty(t, *got)
}

func TestInvalidListOptionsMessageNamesProblem(t *testing.T) {
	c, _ := captureServer(t, "/api/v1/check/list", http.StatusOK, Page[model.Check]{})

	_, err := c.ListChecksPage(testCtx(t), WithDirection(DirectionBefore))
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "cursor"), "error should say what is wrong: %v", err)
}

func TestValidateCheckListOptions(t *testing.T) {
	require.NoError(t, ValidateCheckListOptions())
	require.NoError(t, ValidateCheckListOptions(WithPageSize(5), WithSearch("x"), WithLabel("a", "b")))

	for name, opts := range map[string][]CheckListOption{
		"page size":      {WithPageSize(0)},
		"direction":      {WithDirection(DirectionBefore)},
		"frequency":      {WithMinFrequency(time.Minute), WithMaxFrequency(time.Second)},
		"empty label":    {WithLabel("", "v")},
		"negative freq.": {WithMaxFrequency(-time.Second)},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, ValidateCheckListOptions(opts...), ErrInvalidListOptions)
		})
	}
}

func TestValidateListOptions(t *testing.T) {
	require.NoError(t, ValidateListOptions())
	require.NoError(t, ValidateListOptions(WithPageSize(5), WithCursor("c")))
	require.ErrorIs(t, ValidateListOptions(WithPageSize(-1)), ErrInvalidListOptions)
	require.ErrorIs(t, ValidateListOptions(WithDirection(DirectionBefore)), ErrInvalidListOptions)
}
