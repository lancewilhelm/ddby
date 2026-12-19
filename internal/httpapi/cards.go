package httpapi

import (
	"net/http"
	"time"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

// cardRoutes serves the Cards page: linked credit cards and their benefits.
func (s *Server) cardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cards", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		report, err := ledger.CardBenefits(r.Context(), s.db, r.URL.Query().Get("owner"), time.Now())
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, report)
	}))
	mux.HandleFunc("PUT /api/cards/link", s.wrapAPI(jsonEdit(s, func(r *http.Request, in ledger.CardLinkInput) (any, error) {
		return true, ledger.LinkCard(r.Context(), s.db, in)
	})))
	mux.HandleFunc("DELETE /api/cards/link", s.wrapAPI(jsonEdit(s, func(r *http.Request, in struct{ Account string }) (any, error) {
		return true, ledger.UnlinkCard(r.Context(), s.db, in.Account)
	})))
	mux.HandleFunc("PUT /api/cards/benefit", s.wrapAPI(jsonEdit(s, func(r *http.Request, in ledger.CardBenefitEdit) (any, error) {
		return true, ledger.SetCardBenefit(r.Context(), s.db, in)
	})))
	mux.HandleFunc("POST /api/cards/custom", s.wrapAPI(jsonEdit(s, func(r *http.Request, in ledger.CustomBenefitInput) (any, error) {
		id, err := ledger.AddCustomBenefit(r.Context(), s.db, in)
		return map[string]string{"id": id}, err
	})))
	mux.HandleFunc("DELETE /api/cards/custom", s.wrapAPI(jsonEdit(s, func(r *http.Request, in struct{ Account, Benefit string }) (any, error) {
		return true, ledger.DeleteCustomBenefit(r.Context(), s.db, in.Account, in.Benefit)
	})))
	mux.HandleFunc("POST /api/cards/uses", s.wrapAPI(jsonEdit(s, func(r *http.Request, in ledger.BenefitUseInput) (any, error) {
		id, err := ledger.LogBenefitUse(r.Context(), s.db, in, time.Now())
		return map[string]int64{"id": id}, err
	})))
	mux.HandleFunc("DELETE /api/cards/uses", s.wrapAPI(jsonEdit(s, func(r *http.Request, in struct{ ID int64 }) (any, error) {
		return true, ledger.DeleteBenefitUse(r.Context(), s.db, in.ID)
	})))
	mux.HandleFunc("PUT /api/cards/credit-rule", s.wrapAPI(jsonEdit(s, func(r *http.Request, in ledger.CreditRuleInput) (any, error) {
		return true, ledger.SetCreditRule(r.Context(), s.db, in)
	})))
}

// jsonEdit decodes a JSON body, applies the edit and writes its result.
func jsonEdit[I any](s *Server, apply func(*http.Request, I) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !decodeJSONBody(w, r, &in) {
			return
		}
		result, err := apply(r, in)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, result)
	}
}
