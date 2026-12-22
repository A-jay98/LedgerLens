package httpapi

import (
	"net/http"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/statement"
)

func TestCSVMappingOverHTTP(t *testing.T) {
	a := newApp(t, func(o *testOpts) {
		o.Imports = func(c *imports.Config) { c.Extractor = &statement.FileExtractor{} }
	})
	a.idp.id = alexID
	a.signIn(t, "/")
	if rec := a.call(t, http.MethodPost, "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}
	hh := a.householdID(t)
	acct := a.addAccount(t, hh)

	csv := "Date,Description,Amount,Balance,Currency\n2026-10-05,COFFEE,-5.00,95.00,CAD\n2026-10-06,PAYROLL,10.00,105.00,CAD\n"
	up := decode[Import](t, a.upload(t, "/api/uploads?filename=export.csv&accountId="+acct.String(), []byte(csv)))
	if err := a.imports.Process(t.Context(), hh, up.Id); err != nil {
		t.Fatal(err)
	}
	d := decode[ImportDetail](t, a.call(t, http.MethodGet, "/api/imports/"+up.Id.String(), ""))
	if d.Csv == nil || len(d.Csv.Rows) != 3 || d.Csv.Guess.BalanceColumn == nil || *d.Csv.Guess.BalanceColumn != 3 ||
		len(d.Csv.DateFormats) != 1 || d.Csv.Guess.DateFormat != "2006-1-2" {
		t.Fatalf("preview: %+v", d.Csv)
	}
	// An unusable mapping is refused and saves nothing.
	bad := `{"csvProfile":{"dateColumn":0,"descriptionColumn":1,"dateFormat":"2006-1-2"}}`
	if rec := a.call(t, http.MethodPost, "/api/imports/"+up.Id.String()+"/resolve", bad); rec.Code != http.StatusBadRequest {
		t.Fatalf("incomplete mapping: %d %s", rec.Code, rec.Body)
	}
	good := `{"csvProfile":{"hasHeader":true,"dateColumn":0,"descriptionColumn":1,"amountColumn":2,"balanceColumn":3,"currencyColumn":4,"dateFormat":"2006-1-2"}}`
	if rec := a.call(t, http.MethodPost, "/api/imports/"+up.Id.String()+"/resolve", good); rec.Code != http.StatusAccepted {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body)
	}
	if err := a.imports.Process(t.Context(), hh, up.Id); err != nil {
		t.Fatal(err)
	}
	got := decode[ImportDetail](t, a.call(t, http.MethodGet, "/api/imports/"+up.Id.String(), ""))
	if got.Import.Status != ImportStatusCommitted || got.Csv != nil {
		t.Fatalf("after mapping: %s csv=%v", got.Import.Status, got.Csv)
	}
	list := decode[ListAccounts200JSONResponse](t, a.call(t, http.MethodGet, "/api/accounts", ""))
	if len(list.Accounts) != 1 || list.Accounts[0].CsvProfile == nil || list.Accounts[0].CsvProfile.CurrencyColumn == nil {
		t.Fatalf("the mapping should be on the account: %+v", list.Accounts)
	}
}
