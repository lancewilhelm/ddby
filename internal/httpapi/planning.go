package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lancewilhelm/ddby/internal/integrations"
	"github.com/lancewilhelm/ddby/internal/ledger"
)

func (s *Server) planning(mux *http.ServeMux) {
	s.reviewRoutes(mux)
	mux.HandleFunc("PUT /api/split", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		var input ledger.Split
		if !decodeJSONBody(w, r, &input) {
			return
		}
		if input.Parts == nil {
			writeJSON(w, 400, map[string]string{"error": "Provide split parts or an empty list."})
			return
		}
		if err := ledger.SaveSplit(r.Context(), s.db, input); err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, true)
	}))
	for _, method := range []string{"PUT", "DELETE"} {
		mux.HandleFunc(method+" /api/targets", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
			var input ledger.Target
			if !decodeJSONBody(w, r, &input) {
				return
			}
			if err := ledger.SaveTarget(r.Context(), s.db, input, r.Method == "DELETE"); err != nil {
				s.writeDomainError(w, err)
				return
			}
			writeJSON(w, 200, true)
		}))
	}
	mux.HandleFunc("GET /api/targets", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		out, err := ledger.Targets(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, out)
	}))
	mux.HandleFunc("GET /api/review", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		items, err := ledger.ReviewItems(ctx, s.db, r.URL.Query().Get("audit") == "1")
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		report, err := ledger.Insights(ctx, s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		names, err := ledger.CategoryNames(r.Context(), s.db)
		if err != nil {
			s.writeInternalError(w, "list category names", err)
			return
		}
		ai, provider, _ := s.reviewModel(r, false)
		writeJSON(w, 200, map[string]any{"items": items, "categories": names, "alerts": report.Alerts, "ai": ai.Enabled(), "aiProvider": provider})
	}))
	mux.HandleFunc("GET /api/briefings", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		report, err := ledger.Insights(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		now := time.Now()
		ai, provider, _ := s.reviewModel(r, false)
		writeJSON(w, 200, map[string]any{"weekly": report.Brief(now, false), "monthly": report.Brief(now, true), "ai": ai.Enabled(), "aiProvider": provider})
	}))
	mux.HandleFunc("POST /api/assistant", s.wrapAPI(s.assistant))
}

func (s *Server) assistant(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Merchant, Question, Provider string
		Merchants                    []string
		Interpret                    bool
	}
	if !decodeLimitedBody(w, r, &input, 16<<10) {
		return
	}
	input.Question = strings.TrimSpace(input.Question)
	input.Merchant = strings.TrimSpace(input.Merchant)
	var data any
	var task, source string
	categories := ledger.StandardCategories
	switch {
	case len(input.Merchants) > 0:
		if len(input.Merchants) > 12 || input.Merchant != "" || input.Question != "" || input.Provider == "" {
			writeJSON(w, 400, map[string]string{"error": "Choose up to 12 merchants and a provider."})
			return
		}
		indexed := make(map[int]string)
		for i, m := range input.Merchants {
			if len(m) > 500 || strings.TrimSpace(m) == "" {
				writeJSON(w, 400, map[string]string{"error": "Invalid merchant name."})
				return
			}
			indexed[i+1] = m
		}
		data = indexed
		task = `Classify each numbered merchant. Return only a JSON array of objects like [{"index":1,"category":"Groceries","confidence":"High"}]. Include each index once. Confidence must be High for unambiguous merchants, Medium for likely matches, Low for ambiguous names. Use Other if unsure. Do not assume a transfer from a payment processor alone. Use only these categories: ` + strings.Join(categories, ", ")
	case input.Question != "" && input.Merchant == "" && len(input.Question) <= 1000:
		report, err := ledger.Insights(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		source = report.Answer(input.Question, time.Now())
		if !input.Interpret {
			if source == "" {
				source = "No matching period. Ask about this month, last month, last week or a recorded month such as 2026-11."
			}
			writeJSON(w, 200, map[string]string{"answer": source})
			return
		}
		if source == "" {
			source = "See Insights for the monthly ledger totals."
		}
		months := report.Months[:min(12, len(report.Months))]
		for i := range months {
			months[i].DailySpending = nil
		}
		data = map[string]any{"todayUTC": time.Now().UTC().Format(time.DateOnly), "question": input.Question, "months": months, "weekly": report.Brief(time.Now(), false)}
		task = "Answer the question briefly using only the supplied cash flow and category totals. Periods may be missing or incomplete. Separate currencies. State when data is unavailable. Do not give financial advice."
	case input.Merchant != "" && len(input.Merchant) <= 500 && input.Question == "":
		data = map[string]string{"merchant": input.Merchant}
		task = "Classify the merchant. A restaurant is Dining & Drinks. Choose one category: " + strings.Join(categories, ", ") + "."
	default:
		writeJSON(w, 400, map[string]string{"error": "Enter one merchant or a question up to 1000 bytes."})
		return
	}
	ai, provider, configErr := s.reviewModel(r, input.Provider == "chatgpt")
	if configErr != nil && provider == "chatgpt" {
		writeJSON(w, 503, map[string]string{"error": "Check your ChatGPT connection in Settings. No API key was used."})
		return
	}
	if (input.Provider != "" || provider == "chatgpt") && input.Provider != provider {
		writeJSON(w, 409, map[string]string{"error": "The AI provider changed. Reload the page before trying again."})
		return
	}
	if !ai.Enabled() {
		writeJSON(w, 503, map[string]string{"error": "No model configured."})
		return
	}
	if input.Merchant == "" {
		categories = nil
	}
	answer, err := ai.Complete(r.Context(), task, data, categories)
	if err != nil && provider == "chatgpt" {
		msg := "ChatGPT could not complete the request. Check Settings or retry."
		if errors.Is(err, integrations.ErrLimit) {
			msg = "ChatGPT usage limit reached. Check your plan usage or try later."
		}
		if errors.Is(err, integrations.ErrGrant) {
			msg = "Reconnect ChatGPT in Settings."
		}
		writeJSON(w, 502, map[string]string{"error": msg + " No API key was used."})
		return
	}
	if len(input.Merchants) > 0 {
		predictions, ok := classifications(answer, len(input.Merchants))
		if err != nil || !ok {
			writeJSON(w, 502, map[string]string{"error": "No valid category estimates for this batch. Try again or choose a different model."})
			return
		}
		writeJSON(w, 200, predictions)
		return
	}
	if input.Merchant != "" {
		answer = strings.Trim(answer, ` ."`)
		for _, name := range categories {
			if strings.EqualFold(answer, name) {
				answer = name
			}
		}
	}
	if err != nil || input.Merchant != "" && !slices.Contains(categories, answer) {
		writeJSON(w, 502, map[string]string{"error": "No usable answer. Check the model settings and try again."})
		return
	}
	writeJSON(w, 200, map[string]string{"answer": answer, "source": source})
}
