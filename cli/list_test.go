package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"text/tabwriter"

	sm "github.com/grafana/synthetic-monitoring-agent/pkg/pb/synthetic_monitoring"
	smapi "github.com/grafana/synthetic-monitoring-api-go-client"
	smCli "github.com/grafana/synthetic-monitoring-api-go-client/cli"
	"github.com/grafana/synthetic-monitoring-api-go-client/model"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"
)

const (
	labelFlag    = "--label"
	pageSizeFlag = "--page-size"
	checkCmd     = "check"
)

// listServer fakes the check and probe list endpoints. Like the real API, it
// returns the paginated envelope only when page_size is present and a bare
// array otherwise. Page i is returned for the cursor "c<i>".
type listServer struct {
	url     string
	builds  int // calls to the client builder, which authenticates in real use
	mu      sync.Mutex
	queries []url.Values

	checkPages [][]model.Check
	probePages [][]sm.Probe
}

func (s *listServer) requests() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]url.Values(nil), s.queries...)
}

func (s *listServer) handler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	s.mu.Lock()
	s.queries = append(s.queries, q)
	s.mu.Unlock()

	var (
		n     int
		items func(i int) any
		all   any
	)

	switch r.URL.Path {
	case "/api/v1/check/list":
		n = len(s.checkPages)
		items = func(i int) any { return s.checkPages[i] }

		flat := []model.Check{}
		for _, p := range s.checkPages {
			flat = append(flat, p...)
		}

		all = flat

	case "/api/v1/probe/list":
		n = len(s.probePages)
		items = func(i int) any { return s.probePages[i] }

		flat := []sm.Probe{}
		for _, p := range s.probePages {
			flat = append(flat, p...)
		}

		all = flat

	default:
		http.NotFound(w, r)

		return
	}

	w.Header().Set("Content-Type", "application/json")

	if !q.Has("page_size") {
		writeJSON(w, all)

		return
	}

	idx := 0

	if c := q.Get("cursor"); c != "" {
		idx, _ = strconv.Atoi(c[1:])
	}

	next := ""
	if idx+1 < n {
		next = "c" + strconv.Itoa(idx+1)
	}

	writeJSON(w, map[string]any{
		"items":       items(idx),
		"next_cursor": next,
		"prev_cursor": "",
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func newListServer(t *testing.T) *listServer {
	t.Helper()

	s := &listServer{
		checkPages: [][]model.Check{
			{check(1, "a"), check(2, "b")},
			{check(3, "c")},
		},
		probePages: [][]sm.Probe{
			{{Id: 1, Name: "p1"}, {Id: 2, Name: "p2"}},
			{{Id: 3, Name: "p3"}},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(s.handler))
	t.Cleanup(srv.Close)

	s.url = srv.URL

	return s
}

func check(id int64, job string) model.Check {
	return model.Check{Check: sm.Check{
		Id:       id,
		TenantId: 1,
		Job:      job,
		Target:   job + ".example.com",
		Settings: sm.CheckSettings{Ping: &sm.PingSettings{}},
	}}
}

// run executes the CLI with args and returns what it wrote to stdout.
func (s *listServer) run(t *testing.T, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	newClient := func(*cli.Context) (*smapi.Client, func(context.Context) error, error) {
		s.builds++

		return smapi.NewClient(s.url, "token", nil), func(context.Context) error { return nil }, nil
	}

	newJSONWriter := func(ctx *cli.Context) func(any, string) (bool, error) {
		return func(v any, _ string) (bool, error) {
			if !ctx.Bool("json") {
				return false, nil
			}

			return true, json.NewEncoder(ctx.App.Writer).Encode(v)
		}
	}

	newTabWriter := func(ctx *cli.Context) smCli.WriteFlusher {
		return tabwriter.NewWriter(ctx.App.Writer, 0, 0, 2, ' ', 0)
	}

	svc := smCli.ServiceClient{
		ClientBuilder:     newClient,
		JsonWriterBuilder: newJSONWriter,
		TabWriterBuilder:  newTabWriter,
	}

	app := &cli.App{
		Name:   "sm-client",
		Writer: &out,
		Flags:  []cli.Flag{&cli.BoolFlag{Name: "json"}},
		Commands: cli.Commands{
			{Name: checkCmd, Subcommands: smCli.GetCheckCommands(smCli.ChecksClient(svc))},
			{Name: "probe", Subcommands: smCli.GetProbeCommands(smCli.ProbesClient(svc))},
		},
	}

	err := app.Run(append([]string{"sm-client"}, args...))

	return out.String(), err
}

func TestCheckListWithoutNewFlagsKeepsLegacyRequest(t *testing.T) {
	s := newListServer(t)

	out, err := s.run(t, checkCmd, "list")
	require.NoError(t, err)

	reqs := s.requests()
	require.Len(t, reqs, 1)
	require.Empty(t, reqs[0], "no query: the server returns the bare array")

	require.Contains(t, out, "a.example.com")
	require.Contains(t, out, "c.example.com")
}

func TestCheckListLegacyJSONIsBareArray(t *testing.T) {
	s := newListServer(t)

	out, err := s.run(t, "--json", checkCmd, "list")
	require.NoError(t, err)

	var checks []model.Check

	require.NoError(t, json.Unmarshal([]byte(out), &checks))
	require.Len(t, checks, 3)
}

func TestCheckListFlagsMapToQuery(t *testing.T) {
	testCases := map[string]struct {
		args     []string
		expected url.Values
	}{
		"search": {
			args:     []string{"--search", "example.com"},
			expected: url.Values{"search": {"example.com"}},
		},
		"enabled true": {
			args:     []string{"--enabled"},
			expected: url.Values{"enabled": {"true"}},
		},
		"enabled false": {
			args:     []string{"--enabled=false"},
			expected: url.Values{"enabled": {"false"}},
		},
		"frequencies": {
			args:     []string{"--min-frequency", "10s", "--max-frequency", "1m"},
			expected: url.Values{"min_frequency": {"10000"}, "max_frequency": {"60000"}},
		},
		"labels": {
			args:     []string{labelFlag, "env=prod", labelFlag, "team=sm"},
			expected: url.Values{"label": {"env=prod", "team=sm"}},
		},
		"page size alone": {
			args:     []string{pageSizeFlag, "7"},
			expected: url.Values{},
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			s := newListServer(t)

			_, err := s.run(t, append([]string{checkCmd, "list"}, tc.args...)...)
			require.NoError(t, err)

			reqs := s.requests()
			require.NotEmpty(t, reqs)

			first := reqs[0]
			require.True(t, first.Has("page_size"), "opting in sends a page size")

			first.Del("page_size")
			require.Equal(t, tc.expected, first)
		})
	}
}

func TestCheckListPageSizeIsSent(t *testing.T) {
	s := newListServer(t)

	_, err := s.run(t, checkCmd, "list", pageSizeFlag, "7")
	require.NoError(t, err)

	for _, q := range s.requests() {
		require.Equal(t, "7", q.Get("page_size"))
	}
}

func TestCheckListFiltersWalkAllPages(t *testing.T) {
	s := newListServer(t)

	out, err := s.run(t, checkCmd, "list", "--search", "x", pageSizeFlag, "2")
	require.NoError(t, err)

	reqs := s.requests()
	require.Len(t, reqs, 2)
	require.Equal(t, "c1", reqs[1].Get("cursor"))
	require.Equal(t, "x", reqs[1].Get("search"), "filters are kept on every page")

	for _, job := range []string{"a.example.com", "b.example.com", "c.example.com"} {
		require.Contains(t, out, job)
	}
}

func TestCheckListFiltersJSONIsBareArray(t *testing.T) {
	s := newListServer(t)

	out, err := s.run(t, "--json", checkCmd, "list", "--search", "x")
	require.NoError(t, err)

	var checks []model.Check

	require.NoError(t, json.Unmarshal([]byte(out), &checks), "same shape as without the flags")
	require.Len(t, checks, 3)
}

func TestCheckListRejectsInvalidFlagsWithoutRequest(t *testing.T) {
	testCases := map[string][]string{
		"min above max":      {"--min-frequency", "1m", "--max-frequency", "1s"},
		"page size zero":     {pageSizeFlag, "0"},
		"page size negative": {pageSizeFlag, "-1"},
		"label without =":    {labelFlag, "env"},
		"empty label name":   {labelFlag, "=v"},
	}

	for name, args := range testCases {
		t.Run(name, func(t *testing.T) {
			s := newListServer(t)

			_, err := s.run(t, append([]string{checkCmd, "list"}, args...)...)
			require.Error(t, err)
			require.Empty(t, s.requests(), "request must not be sent")
		})
	}
}

func TestCheckListInvalidOptionsAreTyped(t *testing.T) {
	s := newListServer(t)

	_, err := s.run(t, checkCmd, "list", "--min-frequency", "1m", "--max-frequency", "1s")
	require.ErrorIs(t, err, smapi.ErrInvalidListOptions)
}

func TestCheckListIncludeAlertsCannotBeCombined(t *testing.T) {
	for _, extra := range [][]string{
		{"--search", "x"},
		{"--enabled"},
		{"--min-frequency", "1s"},
		{"--max-frequency", "1m"},
		{labelFlag, "a=b"},
		{pageSizeFlag, "5"},
	} {
		t.Run(extra[0], func(t *testing.T) {
			s := newListServer(t)

			_, err := s.run(t, append([]string{checkCmd, "list", "--include-alerts"}, extra...)...)
			require.Error(t, err)
			require.Contains(t, err.Error(), "include-alerts")
			require.Empty(t, s.requests())
		})
	}
}

func TestProbeListWithoutFlagsKeepsLegacyRequest(t *testing.T) {
	s := newListServer(t)

	out, err := s.run(t, "probe", "list")
	require.NoError(t, err)

	reqs := s.requests()
	require.Len(t, reqs, 1)
	require.Empty(t, reqs[0])
	require.Contains(t, out, "p3")
}

func TestProbeListPageSizeWalksAllPages(t *testing.T) {
	s := newListServer(t)

	out, err := s.run(t, "--json", "probe", "list", pageSizeFlag, "2")
	require.NoError(t, err)

	reqs := s.requests()
	require.Len(t, reqs, 2)
	require.Equal(t, "2", reqs[0].Get("page_size"))
	require.Equal(t, "c1", reqs[1].Get("cursor"))

	var probes []sm.Probe

	require.NoError(t, json.Unmarshal([]byte(out), &probes), "same shape as without the flag")
	require.Len(t, probes, 3)
}

func TestProbeListRejectsInvalidPageSize(t *testing.T) {
	s := newListServer(t)

	_, err := s.run(t, "probe", "list", pageSizeFlag, "0")
	require.Error(t, err)
	require.Empty(t, s.requests())
}

func TestListJSONOfNothingIsAnEmptyArray(t *testing.T) {
	for name, args := range map[string][]string{
		"check legacy":   {checkCmd, "list"},
		"check filtered": {checkCmd, "list", "--search", "nothing"},
		"probe legacy":   {"probe", "list"},
		"probe paged":    {"probe", "list", pageSizeFlag, "5"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newListServer(t)
			s.checkPages = [][]model.Check{{}}
			s.probePages = [][]sm.Probe{{}}

			out, err := s.run(t, append([]string{"--json"}, args...)...)
			require.NoError(t, err)
			require.JSONEq(t, "[]", out, "a script expecting an array must get one")
		})
	}
}

func TestListInvalidOptionsAreRejectedBeforeAuthenticating(t *testing.T) {
	// The client builder installs a token when none is configured, so
	// anything it does has side effects.
	for name, args := range map[string][]string{
		"page size":      {checkCmd, "list", pageSizeFlag, "0"},
		"frequency":      {checkCmd, "list", "--min-frequency", "1m", "--max-frequency", "1s"},
		"empty label":    {checkCmd, "list", labelFlag, "=v"},
		"label format":   {checkCmd, "list", labelFlag, "env"},
		"include alerts": {checkCmd, "list", "--include-alerts", "--search", "x"},
		"probe page":     {"probe", "list", pageSizeFlag, "0"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newListServer(t)

			_, err := s.run(t, args...)
			require.Error(t, err)
			require.Zero(t, s.builds, "the client must not be built for invalid input")
			require.Empty(t, s.requests())
		})
	}
}

func TestCheckListLabelValuesMayContainCommas(t *testing.T) {
	s := newListServer(t)

	_, err := s.run(t, checkCmd, "list", labelFlag, "env=a,b", labelFlag, "team=sm")
	require.NoError(t, err)

	reqs := s.requests()
	require.NotEmpty(t, reqs)
	require.Equal(t, []string{"env=a,b", "team=sm"}, reqs[0]["label"], "label values are not split on commas")
}
