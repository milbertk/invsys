package blinvoiceproduct

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestProductInUseError(t *testing.T) {
	err := fmt.Errorf("delete: %w", &ProductInUseError{Documents: 3})
	if !errors.Is(err, ErrProductInUse) {
		t.Fatal("errors.Is must find ErrProductInUse")
	}
	var inUse *ProductInUseError
	if !errors.As(err, &inUse) || inUse.Documents != 3 {
		t.Fatal("errors.As must give the number of documents")
	}
	if !strings.Contains(err.Error(), "used in 3 issued document(s): set it as Inactive") {
		t.Fatalf("message = %q", err.Error())
	}
	if errors.Is(ErrDuplicateCode, ErrProductInUse) {
		t.Fatal("other errors are not ErrProductInUse")
	}
}
