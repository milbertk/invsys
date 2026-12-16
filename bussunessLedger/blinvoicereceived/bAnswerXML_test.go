package blinvoicereceived

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"
)

func TestAnswerConsecutive(t *testing.T) {
	got, err := answerConsecutive("1", "1", "05", 7)
	if err != nil || got != "00100001050000000007" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := answerConsecutive("001", "00001", "01", 1); err == nil {
		t.Error("01 is not an answer")
	}
	if _, err := answerConsecutive("A01", "00001", "05", 1); err == nil {
		t.Error("letters in the branch")
	}
	if _, err := answerConsecutive("001", "00001", "05", 0); err == nil {
		t.Error("number 0")
	}
}

func TestBuildAnswerXMLOrder(t *testing.T) {
	tax := toUnits(130)
	m := answerMessage{
		Key: strings.Repeat("1", 50), IssuerID: "3101123456", IssuedAt: time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC),
		MessageType: "06", Detail: "Faltó un artículo <dañado> & otro", TaxUnits: &tax, Activity: "6209.0",
		Condition: "02", CreditUnits: toUnits(65), ExpenseUnits: toUnits(1065), TotalUnits: toUnits(1130),
		ReceiverID: "109990999", Consecutive: "00100001060000000001",
	}
	out, err := buildAnswerXML(m)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	order := []string{"<Clave>", "<NumeroCedulaEmisor>", "<FechaEmisionDoc>2026-12-07T10:00:00-06:00<", "<Mensaje>2<",
		"<DetalleMensaje>", "<MontoTotalImpuesto>130.00000<", "<CodigoActividad>6209.0<", "<CondicionImpuesto>02<",
		"<MontoTotalImpuestoAcreditar>65.00000<", "<MontoTotalDeGastoAplicable>1065.00000<", "<TotalFactura>1130.00000<",
		"<NumeroCedulaReceptor>109990999<", "<NumeroConsecutivoReceptor>00100001060000000001<"}
	last := -1
	for _, part := range order {
		i := strings.Index(text, part)
		if i <= last {
			t.Fatalf("%s out of order in %s", part, text)
		}
		last = i
	}
	if !strings.Contains(text, "&lt;dañado&gt; &amp; otro") {
		t.Errorf("detail not escaped: %s", text)
	}
	var probe struct{ XMLName xml.Name }
	if err := xml.Unmarshal(out, &probe); err != nil || probe.XMLName.Local != "MensajeReceptor" || probe.XMLName.Space != answerNamespace {
		t.Errorf("not a MensajeReceptor: %v %v", probe.XMLName, err)
	}

	// A rejection has no condition, credit or expense.
	m.MessageType, m.Condition = "07", ""
	out, err = buildAnswerXML(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"CondicionImpuesto", "MontoTotalImpuestoAcreditar", "MontoTotalDeGastoAplicable"} {
		if strings.Contains(string(out), absent) {
			t.Errorf("07 has %s", absent)
		}
	}
	if !strings.Contains(string(out), "<Mensaje>3<") {
		t.Error("07 -> Mensaje 3")
	}

	// Without tax: no MontoTotalImpuesto; a long detail is cut to 160.
	m.MessageType, m.Condition, m.TaxUnits, m.CreditUnits, m.ExpenseUnits = "05", "04", nil, 0, toUnits(1130)
	m.Detail = strings.Repeat("á", 200)
	out, _ = buildAnswerXML(m)
	if strings.Contains(string(out), "MontoTotalImpuesto>") || !strings.Contains(string(out), strings.Repeat("á", 160)+"</DetalleMensaje>") {
		t.Errorf("no tax / detail cut: %s", out)
	}

	// Bad data is refused.
	bad := []func(*answerMessage){
		func(a *answerMessage) { a.Key = "123" },
		func(a *answerMessage) { a.ReceiverID = "12345678" },
		func(a *answerMessage) { a.Consecutive = "1" },
		func(a *answerMessage) { a.Condition = "09" },
		func(a *answerMessage) { a.IssuerID = "" },
		func(a *answerMessage) { tax := int64(10); a.TaxUnits = &tax; a.CreditUnits = 20 },
	}
	for i, change := range bad {
		copy := m
		change(&copy)
		if _, err := buildAnswerXML(copy); err == nil {
			t.Errorf("bad case %d accepted", i)
		}
	}
}
