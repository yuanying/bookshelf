package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthzReportsAlive(t *testing.T) {
	response := httptest.NewRecorder()
	newHandler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if response.Code != http.StatusOK || response.Body.String() != "ok\n" {
		t.Fatalf("GET /healthz = %d %q, want 200 and %q", response.Code, response.Body.String(), "ok\n")
	}
}
