// Package policy is the server-side authority boundary, independent of Kubernetes RBAC.
package policy

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"
)

// Authorized supports one installation-scoped operator. Empty configuration denies all.
func Authorized(r *http.Request, token string) bool {
	h := r.Header.Get("Authorization")
	if token == "" || !strings.HasPrefix(h, "Bearer ") {
		return false
	}
	a, b := sha256.Sum256([]byte(strings.TrimPrefix(h, "Bearer "))), sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}
