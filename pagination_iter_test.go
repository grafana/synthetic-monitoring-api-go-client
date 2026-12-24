package smapi

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"

	"github.com/grafana/synthetic-monitoring-agent/pkg/pb/synthetic_monitoring"
	"github.com/grafana/synthetic-monitoring-api-go-client/model"
	"github.com/stretchr/testify/require"
)

// pagedServer serves a fixed list of pages from path. Page i is returned for
// the cursor "c<i>"; the first request carries no cursor. It records every
// query it receives. If failAt is not zero, the request for that page index
// replies with a 500.
type pagedServer struct {
	mu      sync.Mutex
	queries []url.Values
}

func (s *pagedServer) requests() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]url.Values(nil), s.queries...)
}

func newPagedServer[T any](t *testing.T, path string, pages [][]T, failAt int) (*Client, *pagedServer) {
	t.Helper()

	orgs := orgs()
	tenant := orgs.findTenantByOrg(1000)

	srvURL, mux, cleanup := newTestServer(t)
	t.Cleanup(cleanup)

	s := &pagedServer{}

	mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := requireMethod(w, r, http.MethodGet); err != nil {
			return
		}

		if _, err := requireAuth(orgs, w, r, tenant.id); err != nil {
			return
		}

		q := r.URL.Query()

		s.mu.Lock()
		s.queries = append(s.queries, q)
		s.mu.Unlock()

		idx := 0

		if c := q.Get("cursor"); c != "" {
			var err error

			idx, err = strconv.Atoi(c[1:])
			if err != nil || idx >= len(pages) {
				writeResponse(w, http.StatusBadRequest, model.ResponseError{Msg: "bad cursor"})

				return
			}
		}

		if failAt != 0 && idx == failAt {
			writeResponse(w, http.StatusInternalServerError, model.ResponseError{Msg: "boom"})

			return
		}

		page := Page[T]{Items: pages[idx]}
		if idx+1 < len(pages) {
			page.NextCursor = "c" + strconv.Itoa(idx+1)
		}

		writeResponse(w, http.StatusOK, page)
	}))

	return NewClient(srvURL, tenant.token, http.DefaultClient), s
}

func checkPages() [][]model.Check {
	mk := func(id int64) model.Check {
		return model.Check{Check: synthetic_monitoring.Check{Id: id, TenantId: 1}}
	}

	return [][]model.Check{{mk(1), mk(2)}, {mk(3), mk(4)}, {mk(5)}}
}

func TestChecksIterWalksAllPages(t *testing.T) {
	c, srv := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

	var ids []int64

	for check, err := range c.ChecksIter(testCtx(t), WithPageSize(2), WithSearch("x")) {
		require.NoError(t, err)

		ids = append(ids, check.Id)
	}

	require.Equal(t, []int64{1, 2, 3, 4, 5}, ids)

	reqs := srv.requests()
	require.Len(t, reqs, 3)

	require.Empty(t, reqs[0].Get("cursor"))
	require.Equal(t, "c1", reqs[1].Get("cursor"))
	require.Equal(t, "c2", reqs[2].Get("cursor"))

	for _, q := range reqs {
		require.Equal(t, "2", q.Get(paramPageSize), "page size is kept on every page")
		require.Equal(t, "x", q.Get("search"), "filters are kept on every page")
	}
}

func TestChecksIterStartsFromCursor(t *testing.T) {
	c, srv := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

	var n int

	for _, err := range c.ChecksIter(testCtx(t), WithCursor("c2")) {
		require.NoError(t, err)

		n++
	}

	require.Equal(t, 1, n)
	require.Len(t, srv.requests(), 1)
}

func TestChecksIterEarlyBreakStopsFetching(t *testing.T) {
	c, srv := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

	for _, err := range c.ChecksIter(testCtx(t)) {
		require.NoError(t, err)

		break
	}

	require.Len(t, srv.requests(), 1, "no page is fetched after the loop stops")
}

func TestChecksIterEmptyList(t *testing.T) {
	c, srv := newPagedServer(t, "/api/v1/check/list", [][]model.Check{{}}, 0)

	for check, err := range c.ChecksIter(testCtx(t)) {
		t.Fatalf("no items expected, got %v, %v", check, err)
	}

	require.Len(t, srv.requests(), 1)
}

func TestChecksIterErrorMidWalk(t *testing.T) {
	c, srv := newPagedServer(t, "/api/v1/check/list", checkPages(), 1)

	var (
		ids  []int64
		errs []error
	)

	for check, err := range c.ChecksIter(testCtx(t), WithPageSize(2)) {
		if err != nil {
			errs = append(errs, err)

			continue
		}

		ids = append(ids, check.Id)
	}

	require.Equal(t, []int64{1, 2}, ids, "items before the failure are delivered")
	require.Len(t, errs, 1, "the error is yielded once and the walk ends")

	var httpErr *HTTPError
	require.ErrorAs(t, errs[0], &httpErr)
	require.Equal(t, http.StatusInternalServerError, httpErr.Code)
	require.Len(t, srv.requests(), 2)
}

func TestChecksIterInvalidOptions(t *testing.T) {
	testCases := map[string][]CheckListOption{
		"invalid option":   {WithPageSize(0)},
		"direction before": {WithCursor("c1"), WithDirection(DirectionBefore)},
	}

	for name, opts := range testCases {
		t.Run(name, func(t *testing.T) {
			c, srv := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

			var errs []error

			for _, err := range c.ChecksIter(testCtx(t), opts...) {
				errs = append(errs, err)
			}

			require.Len(t, errs, 1)
			require.ErrorIs(t, errs[0], ErrInvalidListOptions)
			require.Empty(t, srv.requests(), "request must not be sent")
		})
	}
}

func TestChecksIterRequiresToken(t *testing.T) {
	c := NewClient("http://127.0.0.1:0", "", http.DefaultClient)

	var errs []error

	for _, err := range c.ChecksIter(context.Background()) {
		errs = append(errs, err)
	}

	require.Len(t, errs, 1)
	require.ErrorIs(t, errs[0], ErrAuthorizationTokenRequired)
}

func TestChecksIterContextCancelled(t *testing.T) {
	c, srv := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	var (
		n    int
		errs []error
	)

	for _, err := range c.ChecksIter(ctx, WithPageSize(2)) {
		if err != nil {
			errs = append(errs, err)

			continue
		}

		n++

		if n == 2 { // the whole first page has been consumed
			cancel()
		}
	}

	require.Equal(t, 2, n)
	require.Len(t, errs, 1)
	require.ErrorIs(t, errs[0], context.Canceled)
	require.Len(t, srv.requests(), 1, "no request is made once the context is done")
}

func TestChecksIterRepeatedCursorIsAnError(t *testing.T) {
	// A server that keeps returning the cursor it was given would loop the
	// client forever.
	orgs := orgs()
	tenant := orgs.findTenantByOrg(1000)

	srvURL, mux, cleanup := newTestServer(t)
	t.Cleanup(cleanup)

	var calls int

	mux.Handle("/api/v1/check/list", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := requireAuth(orgs, w, r, tenant.id); err != nil {
			return
		}

		calls++

		writeResponse(w, http.StatusOK, Page[model.Check]{
			Items:      []model.Check{{Check: synthetic_monitoring.Check{Id: 1}}},
			NextCursor: "same",
		})
	}))

	c := NewClient(srvURL, tenant.token, http.DefaultClient)

	var errs []error

	for _, err := range c.ChecksIter(testCtx(t), WithCursor("same")) {
		if err != nil {
			errs = append(errs, err)
		}
	}

	require.Len(t, errs, 1)
	require.ErrorIs(t, errs[0], ErrUnexpectedResponse)
	require.Equal(t, 1, calls)
}

func TestProbesIterWalksAllPages(t *testing.T) {
	pages := [][]synthetic_monitoring.Probe{{{Id: 1}, {Id: 2}}, {{Id: 3}}}
	c, srv := newPagedServer(t, "/api/v1/probe/list", pages, 0)

	var ids []int64

	for probe, err := range c.ProbesIter(testCtx(t), WithPageSize(2)) {
		require.NoError(t, err)

		ids = append(ids, probe.Id)
	}

	require.Equal(t, []int64{1, 2, 3}, ids)
	require.Len(t, srv.requests(), 2)
}

func TestProbesIterInvalidOptions(t *testing.T) {
	c, srv := newPagedServer(t, "/api/v1/probe/list", [][]synthetic_monitoring.Probe{{}}, 0)

	var errs []error

	for _, err := range c.ProbesIter(testCtx(t), WithDirection(DirectionBefore)) {
		errs = append(errs, err)
	}

	require.Len(t, errs, 1)
	require.ErrorIs(t, errs[0], ErrInvalidListOptions)
	require.Empty(t, srv.requests())
}

func collectCheckIDs(t *testing.T, seq func(yield func(model.Check, error) bool)) []int64 {
	t.Helper()

	var ids []int64

	for check, err := range seq {
		require.NoError(t, err)

		ids = append(ids, check.Id)
	}

	return ids
}

func TestChecksIterCanBeRangedTwice(t *testing.T) {
	testCases := map[string][]CheckListOption{
		"from the start":  {WithPageSize(2)},
		"from the cursor": {WithPageSize(2), WithCursor("c1")},
	}

	for name, opts := range testCases {
		t.Run(name, func(t *testing.T) {
			c, srv := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

			seq := c.ChecksIter(testCtx(t), opts...)

			first := collectCheckIDs(t, seq)
			second := collectCheckIDs(t, seq)

			require.NotEmpty(t, first)
			require.Equal(t, first, second, "every range walks the same pages")

			reqs := srv.requests()
			require.Equal(t, reqs[:len(reqs)/2], reqs[len(reqs)/2:], "and sends the same requests")
		})
	}
}

func TestChecksIterConcurrentRanges(t *testing.T) {
	c, _ := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

	seq := c.ChecksIter(testCtx(t), WithPageSize(2), WithLabel("a", "b"))

	var wg sync.WaitGroup

	results := make([][]int64, 4)

	for i := range results {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for check, err := range seq {
				if err == nil {
					results[i] = append(results[i], check.Id)
				}
			}
		}()
	}

	wg.Wait()

	for _, ids := range results {
		require.Equal(t, []int64{1, 2, 3, 4, 5}, ids)
	}
}

func TestIterInvalidOptionsTwiceIsStable(t *testing.T) {
	// validate must not write into state shared between ranges.
	c, _ := newPagedServer(t, "/api/v1/check/list", checkPages(), 0)

	seq := c.ChecksIter(testCtx(t), WithPageSize(0), WithDirection(DirectionBefore))

	for range 2 {
		for _, err := range seq {
			require.ErrorIs(t, err, ErrInvalidListOptions)
		}
	}
}
