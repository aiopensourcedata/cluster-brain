package policy

import (
	"net/http/httptest"
	"testing"
)

func TestTokenAuthorization(t *testing.T) {
	for _, tc := range []struct {
		header, token string
		want          bool
	}{{"Bearer correct", "correct", true}, {"Bearer wrong", "correct", false}, {"", "correct", false}, {"Bearer ", "", false}, {"Basic correct", "correct", false}, {"Bearer correct ", "correct", false}} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", tc.header)
		if Authorized(r, tc.token) != tc.want {
			t.Errorf("unexpected authorization for %q", tc.header)
		}
	}
}
