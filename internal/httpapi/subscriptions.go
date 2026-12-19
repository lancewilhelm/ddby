package httpapi

import (
	"net/http"
	"time"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

func (s *Server) subscriptionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/subscriptions", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		report, err := ledger.Subscriptions(r.Context(), s.db, time.Now())
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, report)
	}))
	mux.HandleFunc("PUT /api/subscriptions", s.wrapAPI(jsonEdit(s, func(r *http.Request, in ledger.SubscriptionInput) (any, error) {
		return true, ledger.SetSubscription(r.Context(), s.db, in)
	})))
}
