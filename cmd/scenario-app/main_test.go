package main

import (
	"net/http/httptest"
	"testing"
)

func TestFixtureHealthAndMissingReadinessPath(t *testing.T) {
	for path, want := range map[string]int{"/": 200, "/ready": 200, "/live": 200, "/absent": 404} {
		w := httptest.NewRecorder()
		handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatal(path, w.Code)
		}
	}
}
