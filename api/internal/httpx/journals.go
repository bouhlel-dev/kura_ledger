package httpx

import (
	"net/http"

	"github.com/kura-project/kura/api/internal/aip"
)

// handleGetJournal serves GET /v1/journals/{journal} (AIP-131). A journal is
// immutable, so there is no update or delete; a correction is posted as a new
// reversing journal.
func (s *Server) handleGetJournal(w http.ResponseWriter, r *http.Request) {
	journalID, verb := splitVerb(r.PathValue("journal"))
	if verb != "" {
		s.fail(w, r, aip.New(aip.CodeNotFound, "UNKNOWN_ACTION", verb))
		return
	}
	journal, entries, err := s.svc.GetJournal(r.Context(), s.repo(r), journalID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, newJournalView(journal, entries), readMask(r))
}
