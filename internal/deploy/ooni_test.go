package deploy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"interzone/internal/config"
)

func TestCensorshipChecks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("domain") {
		case "example.org": // tested, fine; 2 tests from IR say too little
			fmt.Fprint(w, `{"result":[{"probe_cc":"DE","measurement_start_day":"2026-11-20","anomaly_count":1,"measurement_count":40},{"probe_cc":"IR","measurement_start_day":"2026-11-20","anomaly_count":1,"measurement_count":2}]}`)
		case "matrix.example.org":
			fmt.Fprint(w, `{"result":[{"probe_cc":"IR","measurement_start_day":"2026-11-20","anomaly_count":0,"measurement_count":4},{"probe_cc":"IR","measurement_start_day":"2026-11-21","anomaly_count":8,"confirmed_count":4,"measurement_count":16},{"probe_cc":"NL","measurement_start_day":"2026-11-21","measurement_count":9}]}`)
		default:
			fmt.Fprint(w, `{"result":[]}`)
		}
	}))
	defer srv.Close()
	defer func(old string) { ooniAPI = old }(ooniAPI)
	ooniAPI = srv.URL

	c := config.Default()
	c.Domain = "example.org"
	got := censorshipChecks(context.Background(), c)
	if len(got) != 2 {
		t.Fatalf("want a finding for each hostname, got %+v", got)
	}
	if got[0].Level != Pass || !strings.Contains(got[0].Detail, "42 tests in 2 countries") {
		t.Errorf("2 tests from IR say too little to call it blocked: %+v", got[0])
	}
	if got[1].Level != Fail || !strings.Contains(got[1].Detail, "IR: 12 of 20 tests blocked (4 by a block page), since 2026-11-21") {
		t.Errorf("a confirmed block fails, with the day it began: %+v", got[1])
	}

	c.Overrides["matrix_server_fqn_matrix"] = `"chat.example.net"`
	if got := censorshipChecks(context.Background(), c); got[1].Name != "chat.example.net" || !strings.Contains(got[1].Detail, "no tests") {
		t.Errorf("a moved address is what's asked about: %+v", got[1])
	}
}
