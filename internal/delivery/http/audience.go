// Package http memuat handler dan route REST.
package http

import (
	"net/http"
	"slices"

	"github.com/kurnhyalcantara/kingler/pkg/authuser"
	"github.com/kurnhyalcantara/kingler/pkg/httpapi"

	"github.com/kurnhyalcantara/corsola/internal/domain"
)

// audienceBankPortal adalah klaim aud token Bank Administration Portal.
const audienceBankPortal = "bank-admin"

// bankPortalOnly dipasang setelah httpapi.AuthenticatedUser (PRD §11.2).
func bankPortalOnly(rd *httpapi.Renderer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ := authuser.FromContext(r.Context())
			if !slices.Contains(user.Aud, audienceBankPortal) {
				rd.Error(w, r, domain.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
