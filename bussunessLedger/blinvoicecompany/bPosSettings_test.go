package blinvoicecompany

import "testing"

// invsys #28: what the point of sale does after a sale.
func TestNormalizeTicketOutput(t *testing.T) {
	for in, want := range map[string]string{"print_80mm": "PRINT_80MM", " PDF_EMAIL ": "PDF_EMAIL"} {
		if got, err := NormalizeTicketOutput(in); err != nil || got != want {
			t.Fatalf("%q -> %q (%v)", in, got, err)
		}
	}
	for _, bad := range []string{"", "PRINT", "58MM"} {
		if _, err := NormalizeTicketOutput(bad); err == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
}
