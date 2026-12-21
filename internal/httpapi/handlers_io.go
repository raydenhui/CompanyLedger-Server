package httpapi

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/raydenhui/CompanyLedger-Server/internal/db"
	"github.com/raydenhui/CompanyLedger-Server/internal/domain"
)

func (s *Server) handleImportCSV(w http.ResponseWriter, r *http.Request) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	var csvReader io.Reader

	switch {
	case strings.Contains(ct, "application/json"):
		var body struct {
			CSV string `json:"csv"`
		}
		if status, err := decodeJSON(w, r, &body, 8<<20); err != nil {
			writeError(w, status, err.Error())
			return
		}
		csvReader = strings.NewReader(body.CSV)

	case strings.Contains(ct, "multipart/form-data"):
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart upload")
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "missing 'file' form field")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 8<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read uploaded csv")
			return
		}
		csvReader = bytes.NewReader(data)

	default:
		data, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read csv body")
			return
		}
		csvReader = bytes.NewReader(data)
	}

	authCtx := getAuth(r)
	parsed, err := domain.ParseLedgerCSV(csvReader, authCtx.Name, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	imported, skipped, err := s.fcStore(r).ImportTransactions(parsed.Parsed)
	if err != nil {
		if errors.Is(err, db.ErrInsufficientBalance) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to import transactions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imported": imported,
		"skipped":  skipped,
		"errors":   parsed.Errors,
	})
}

func (s *Server) handleExportCSV(w http.ResponseWriter, r *http.Request) {
	authCtx := getAuth(r)
	fcStore := s.fcStore(r)
	settings, err := fcStore.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	if isRestrictedViewer(authCtx) &&
		(settings.PrivacyMode == domain.PrivacyPrivateMembers || settings.PrivacyMode == domain.PrivacyOfficersOnly) {
		writeError(w, http.StatusForbidden, "csv export is restricted by this free company's privacy policy")
		return
	}
	txs, err := fcStore.ListOrderedTransactions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load transactions")
		return
	}
	var buf bytes.Buffer
	if err := domain.WriteLedgerCSV(&buf, txs); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to format csv")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="companyledger-transactions.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleSampleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="companyledger-sample.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, domain.SampleCSVTemplate())
}
