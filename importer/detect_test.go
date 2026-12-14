package importer

import (
	"strings"
	"testing"
)

func TestParseTellsTheBankFromTheHeader(t *testing.T) {
	revolut := revolutHeader +
		"Card Payment,Current,2026-11-02 08:00:00,2026-11-02 09:00:00,Corner Store,-5.00,0.00,AUD,COMPLETED,95.00\n"
	paypal := paypalHeader +
		paypalRow("3/11/2026", "15:00:13", "General payment", "-5.00", "-5.00", "PAY1", "Corner Store Online", "")

	for want, file := range map[string]string{"revolut": revolut, "paypal": paypal} {
		p, err := Parse(strings.NewReader(file))
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		if p.Source != want || len(p.Entries) != 1 {
			t.Errorf("%s file read as %q with %d entries", want, p.Source, len(p.Entries))
		}
	}

	_, err := Parse(strings.NewReader("Date,Narrative,Debit,Credit\n01/11/2026,COLES,5.00,\n"))
	if err == nil || !strings.Contains(err.Error(), "Revolut") || !strings.Contains(err.Error(), "PayPal") {
		t.Errorf("an unknown export: %v, want an error naming the banks known", err)
	}
}
