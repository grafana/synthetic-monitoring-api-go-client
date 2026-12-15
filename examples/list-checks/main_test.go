package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	sm "github.com/grafana/synthetic-monitoring-agent/pkg/pb/synthetic_monitoring"
	smapi "github.com/grafana/synthetic-monitoring-api-go-client"
	"github.com/grafana/synthetic-monitoring-api-go-client/model"
	"github.com/stretchr/testify/require"
)

func TestListChecksReadsEveryPage(t *testing.T) {
	mk := func(id int64, job string) model.Check {
		return model.Check{Check: sm.Check{Id: id, Job: job, Target: job + ".example.com", Enabled: true}}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := map[string]any{"items": []model.Check{mk(1, "first")}, "next_cursor": "c1"}
		if r.URL.Query().Get("cursor") == "c1" {
			page = map[string]any{"items": []model.Check{mk(2, "second")}, "next_cursor": ""}
		}

		if err := json.NewEncoder(w).Encode(page); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)

	var out bytes.Buffer

	err := listChecks(context.Background(), smapi.NewClient(srv.URL, "token", nil), &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), "first.example.com")
	require.Contains(t, out.String(), "second.example.com")
}

func TestListChecksReportsErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	var out bytes.Buffer

	err := listChecks(context.Background(), smapi.NewClient(srv.URL, "token", nil), &out)
	require.Error(t, err)
	require.Empty(t, out.String(), "nothing is printed when listing fails")
}
