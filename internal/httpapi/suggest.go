package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/lancewilhelm/ddby/internal/integrations"
	"github.com/lancewilhelm/ddby/internal/ledger"
)

// SuggestStatus reports the state of the active or most recent background AI suggestion job.
type SuggestStatus struct {
	ID        int64  `json:"id"`
	Running   bool   `json:"running"`
	Audit     bool   `json:"audit"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	Done      bool   `json:"done"`
	Stopped   bool   `json:"stopped"`
	Error     string `json:"error,omitempty"`
}

type suggestJob struct {
	id        int64
	running   bool
	audit     bool
	completed int
	total     int
	done      bool
	stopped   bool
	errMsg    string
	cancel    context.CancelFunc
	doneCh    chan struct{}
}

func (j *suggestJob) status() SuggestStatus {
	if j == nil {
		return SuggestStatus{}
	}
	return SuggestStatus{
		ID:        j.id,
		Running:   j.running,
		Audit:     j.audit,
		Completed: j.completed,
		Total:     j.total,
		Done:      j.done,
		Stopped:   j.stopped,
		Error:     j.errMsg,
	}
}

func (s *Server) suggestStatus() SuggestStatus {
	s.suggestMu.Lock()
	defer s.suggestMu.Unlock()
	return s.suggestJob.status()
}

// suggestItem is one entry sent to the model. Transactions that share a
// merchant and note get one estimate, so a note splits its transaction from the
// rest of that merchant's group.
type suggestItem struct {
	Merchant string `json:"merchant"`
	Note     string `json:"note,omitempty"`
}

func batchClassifyTask() string {
	return `Classify each numbered transaction by its merchant. Some transactions also have a note that the account holder wrote about what the purchase was for. When a note is present, treat it as the best evidence of the category, even for a payment processor such as PayPal or Venmo, and give High confidence when the note is clear. Return only a JSON array of objects like [{"index":1,"category":"Groceries","confidence":"High"}]. Include each index once. Confidence must be High for unambiguous merchants, Medium for likely matches, Low for ambiguous names. Use Other if unsure. Do not assume a transfer from a payment processor alone. Use only these categories: ` + strings.Join(ledger.StandardCategories, ", ")
}

func validateSuggestModel(ai integrations.AI, provider, expected string, configErr error) (int, string) {
	if configErr != nil && provider == "chatgpt" {
		if errors.Is(configErr, integrations.ErrGrant) {
			return 503, "Reconnect ChatGPT in Settings. No API key was used."
		}
		return 503, "Check your ChatGPT connection in Settings. No API key was used."
	}
	if (expected != "" || provider == "chatgpt") && expected != provider {
		return 409, "The AI provider changed. Reload the page before trying again."
	}
	if !ai.Enabled() {
		return 503, "No model configured."
	}
	return 0, ""
}

func (s *Server) startSuggest(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Items []struct {
			Account string `json:"account"`
			ID      string `json:"id"`
		} `json:"items"`
		Provider string `json:"provider"`
		Audit    bool   `json:"audit"`
	}
	if !decodeLimitedBody(w, r, &input, 2<<20) {
		return
	}
	if len(input.Items) == 0 || len(input.Items) > 5000 || input.Provider == "" {
		writeJSON(w, 400, map[string]string{"error": "Choose between 1 and 5,000 transactions and a provider."})
		return
	}

	planPath := s.planPath(r)
	ai, provider, configErr := s.reviewModelAt(r.Context(), planPath, false)
	if status, msg := validateSuggestModel(ai, provider, input.Provider, configErr); status != 0 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}

	query := `SELECT e.description,coalesce(n.note,'') FROM entries e LEFT JOIN transaction_notes n USING(account_key,id)
 WHERE e.account_key=? AND e.id=? AND e.pending=0 AND e.source='Unmatched'`
	if input.Audit {
		query = `SELECT e.description,coalesce(n.note,'') FROM entries e LEFT JOIN transaction_notes n USING(account_key,id)
 WHERE e.account_key=? AND e.id=? AND e.pending=0 AND e.source IN ('Manual','Automatic','Rule')`
	}
	stmt, err := s.db.PrepareContext(r.Context(), query)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	defer stmt.Close()

	seenItems := make(map[[2]string]struct{}, len(input.Items))
	groups := make(map[suggestItem][][2]string)
	merchants := make([]suggestItem, 0)
	for _, item := range input.Items {
		k := [2]string{item.Account, item.ID}
		if item.Account == "" || item.ID == "" {
			continue
		}
		if _, dup := seenItems[k]; dup {
			continue
		}
		seenItems[k] = struct{}{}
		var desc, note string
		err := stmt.QueryRowContext(r.Context(), item.Account, item.ID).Scan(&desc, &note)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		merchant := suggestItem{Merchant: ledger.Merchant(desc), Note: note}
		if merchant.Merchant == "" {
			continue
		}
		if _, exists := groups[merchant]; !exists {
			merchants = append(merchants, merchant)
		}
		groups[merchant] = append(groups[merchant], k)
	}
	if len(merchants) == 0 {
		writeJSON(w, 400, map[string]string{"error": "Choose at least one posted transaction with a merchant name."})
		return
	}

	s.suggestMu.Lock()
	if s.suggestJob != nil && s.suggestJob.running {
		s.suggestMu.Unlock()
		writeJSON(w, 409, map[string]string{"error": "AI suggestions are already running."})
		return
	}
	s.suggestSeq++
	ctx, cancel := context.WithCancel(s.jobCtx)
	job := &suggestJob{
		id:      s.suggestSeq,
		running: true,
		audit:   input.Audit,
		total:   len(merchants),
		cancel:  cancel,
		doneCh:  make(chan struct{}),
	}
	s.suggestJob = job
	status := job.status()
	s.suggestMu.Unlock()

	go s.runSuggestJob(job, ctx, planPath, input.Provider, merchants, groups)
	writeJSON(w, http.StatusAccepted, status)
}

func (s *Server) runSuggestJob(job *suggestJob, ctx context.Context, planPath, expectedProvider string, merchants []suggestItem, groups map[suggestItem][][2]string) {
	defer func() {
		job.cancel()
		s.suggestMu.Lock()
		job.running = false
		s.suggestMu.Unlock()
		close(job.doneCh)
	}()

	fail := func(msg string) {
		s.suggestMu.Lock()
		if !job.stopped {
			job.errMsg = msg
		}
		s.suggestMu.Unlock()
	}
	markStopped := func() {
		s.suggestMu.Lock()
		job.stopped = true
		s.suggestMu.Unlock()
	}

	task := batchClassifyTask()
	for offset := 0; offset < len(merchants); offset += 12 {
		if ctx.Err() != nil {
			markStopped()
			return
		}
		ai, provider, configErr := s.reviewModelAt(ctx, planPath, true)
		if ctx.Err() != nil {
			markStopped()
			return
		}
		if status, msg := validateSuggestModel(ai, provider, expectedProvider, configErr); status != 0 {
			fail(msg)
			return
		}

		end := min(offset+12, len(merchants))
		batch := merchants[offset:end]
		indexed := make(map[int]suggestItem, len(batch))
		for i, m := range batch {
			indexed[i+1] = m
		}

		answer, err := ai.Complete(ctx, task, indexed, nil)
		if ctx.Err() != nil {
			markStopped()
			return
		}
		if err != nil && provider == "chatgpt" {
			msg := "ChatGPT could not complete the request. Check Settings or retry."
			if errors.Is(err, integrations.ErrLimit) {
				msg = "ChatGPT usage limit reached. Check your plan usage or try later."
			}
			if errors.Is(err, integrations.ErrGrant) {
				msg = "Reconnect ChatGPT in Settings."
			}
			fail(msg + " No API key was used.")
			return
		}
		predictions, ok := classifications(answer, len(batch))
		if err != nil || !ok {
			fail("No valid category estimates for this batch. Try again or choose a different model.")
			return
		}

		toSave := make([]ledger.AISuggestion, 0, len(batch))
		for i, pred := range predictions {
			for _, key := range groups[batch[i]] {
				toSave = append(toSave, ledger.AISuggestion{
					Account:    key[0],
					ID:         key[1],
					Category:   pred.Category,
					Confidence: pred.Confidence,
				})
			}
		}
		if err := ledger.SaveAISuggestions(ctx, s.db, job.audit, toSave); err != nil {
			if ctx.Err() != nil {
				markStopped()
				return
			}
			s.logger.Error("save AI suggestions", "error", err)
			fail("Could not save AI suggestions.")
			return
		}

		s.suggestMu.Lock()
		job.completed = end
		s.suggestMu.Unlock()
	}

	s.suggestMu.Lock()
	job.done = true
	s.suggestMu.Unlock()
}

func (s *Server) getSuggest(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, s.suggestStatus())
}

func (s *Server) stopSuggest(w http.ResponseWriter, r *http.Request) {
	s.suggestMu.Lock()
	var cancel context.CancelFunc
	var doneCh chan struct{}
	if s.suggestJob != nil && s.suggestJob.running {
		s.suggestJob.stopped = true
		cancel = s.suggestJob.cancel
		doneCh = s.suggestJob.doneCh
	}
	s.suggestMu.Unlock()

	if cancel != nil {
		cancel()
		select {
		case <-doneCh:
		case <-r.Context().Done():
		}
	}
	writeJSON(w, 200, s.suggestStatus())
}

func (s *Server) clearSuggestions(w http.ResponseWriter, r *http.Request) {
	audit := r.URL.Query().Get("audit") == "1"
	s.suggestMu.Lock()
	if s.suggestJob != nil && s.suggestJob.running {
		s.suggestMu.Unlock()
		writeJSON(w, 409, map[string]string{"error": "Stop AI suggestions before clearing estimates."})
		return
	}
	s.suggestMu.Unlock()

	if err := ledger.ClearAISuggestions(r.Context(), s.db, audit); err != nil {
		s.writeDomainError(w, err)
		return
	}

	s.suggestMu.Lock()
	if s.suggestJob != nil && !s.suggestJob.running && s.suggestJob.audit == audit {
		s.suggestJob = nil
	}
	s.suggestMu.Unlock()
	writeJSON(w, 200, true)
}
