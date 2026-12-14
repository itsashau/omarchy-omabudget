package api

import (
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/karamble/omarchy-omabudget/domain"
	"github.com/karamble/omarchy-omabudget/importer"
	"github.com/karamble/omarchy-omabudget/store"
)

type importIn struct {
	// Source names the bank whose export this is, "revolut" or "paypal";
	// left out, it is told from the file's header.
	Source string `json:"source"`
	// Path is the export, inside the home directory, like export's.
	Path string `json:"path"`
	// Commit applies the import; without it the answer is the preview and
	// nothing is written.
	Commit bool `json:"commit"`
}

// parsers are the banks an export can be read from.
var parsers = map[string]func([]byte) (domain.ImportPlan, error){
	"revolut": func(b []byte) (domain.ImportPlan, error) { return importer.ParseRevolut(bytes.NewReader(b)) },
	"paypal":  func(b []byte) (domain.ImportPlan, error) { return importer.ParsePayPal(bytes.NewReader(b)) },
}

// handleImport previews or applies a bank's CSV export. The file is read by
// path rather than sent, because a year of statements is larger than any
// request body the daemon takes.
func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	l, ok := s.ledgerOr(w)
	if !ok {
		return
	}
	var in importIn
	if !s.decode(w, r, &in) {
		return
	}
	source := strings.ToLower(strings.TrimSpace(in.Source))
	parse, known := parsers[source]
	if source == "" {
		// No bank named: the header says whose export it is.
		parse, known = func(b []byte) (domain.ImportPlan, error) { return importer.Parse(bytes.NewReader(b)) }, true
	}
	if !known {
		s.fail(w, fmt.Errorf("source %q: the banks known are %s", in.Source,
			strings.Join(slices.Sorted(maps.Keys(parsers)), ", ")))
		return
	}
	dir, name, err := userFile(in.Path)
	if err != nil {
		s.fail(w, err)
		return
	}
	d, err := store.Open(dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer d.Close()
	// A download is usually readable by others; that is no reason to refuse it.
	raw, err := d.Read(name, 0o777)
	if err != nil {
		s.fail(w, err)
		return
	}
	plan, err := parse(raw)
	if err != nil {
		s.fail(w, err)
		return
	}
	res, err := l.Import(r.Context(), plan, in.Commit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, s.logger, http.StatusOK, res)
}
