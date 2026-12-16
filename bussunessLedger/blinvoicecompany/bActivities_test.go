package blinvoicecompany

import (
	"reflect"
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

func TestValidateActivitiesSingleBecomesDefault(t *testing.T) {
	got, err := ValidateActivities([]ActivityInput{{Code: " 561001 ", Description: strPtr("  Restaurant  ")}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].ActivityCode != "561001" || !got[0].IsDefault || *got[0].Description != "Restaurant" {
		t.Fatalf("bad result: %+v", got)
	}
}

func TestValidateActivitiesRules(t *testing.T) {
	ok := []ActivityInput{{Code: "561001", IsDefault: true}, {Code: "562100"}}
	if got, err := ValidateActivities(ok); err != nil || !got[0].IsDefault || got[1].IsDefault {
		t.Fatalf("two activities, one default must pass: %v %+v", err, got)
	}
	cases := map[string][]ActivityInput{
		"required": {},
		"default":  {{Code: "561001"}, {Code: "562100"}},                                   // no default
		"only one": {{Code: "561001", IsDefault: true}, {Code: "562100", IsDefault: true}}, // two defaults
		"repeated": {{Code: "561001", IsDefault: true}, {Code: "561001"}},
		"code":     {{Code: "abc"}},
	}
	for want, list := range cases {
		_, err := ValidateActivities(list)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: expected an error with %q, got %v", want, want, err)
		}
	}
	long := make([]ActivityInput, MaxActivities+1)
	if _, err := ValidateActivities(long); err == nil || !strings.Contains(err.Error(), "maximum") {
		t.Fatalf("too many must fail: %v", err)
	}
}

func TestActivitiesMissing(t *testing.T) {
	if got := activitiesMissing(nil); !reflect.DeepEqual(got, []string{MissingEconomicActivity}) {
		t.Fatalf("none: %v", got)
	}
	list := []invoicecompany.EconomicActivityS{{ActivityCode: "561001", Active: true, IsDefault: true}}
	if got := activitiesMissing(list); got != nil {
		t.Fatalf("with default: %v", got)
	}
}
