package importer

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
)

// banks are the exports Parse knows, each told apart by columns in its
// header that no other has.
var banks = []struct {
	name  string
	marks []string
	parse func(io.Reader) (Plan, error)
}{
	{"revolut", []string{"Started Date", "Product"}, ParseRevolut},
	{"paypal", []string{"Transaction ID", "Reference Txn ID"}, ParsePayPal},
}

// Parse reads an export from any bank it knows, telling which from the
// header row, so nobody has to say whose file it is.
func Parse(r io.Reader) (Plan, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return Plan{}, err
	}
	line, _, _ := bufio.NewReader(bytes.NewReader(raw)).ReadLine()
	header, _ := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(line, []byte("\ufeff")))).Read()
	for i := range header {
		header[i] = strings.TrimSpace(header[i])
	}
	for _, b := range banks {
		if containsAll(header, b.marks) {
			return b.parse(bytes.NewReader(raw))
		}
	}
	return Plan{}, errors.New("not an export this knows: it reads Revolut statements and PayPal activity downloads (CSV)")
}

// Banks lists the sources Parse knows, by name.
func Banks() []string {
	var out []string
	for _, b := range banks {
		out = append(out, b.name)
	}
	return out
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}
