package httpapi

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSharedTransactionsRulesAndShares(t *testing.T) {
	e := newTxnEnv(t)
	partner := uuid.New()
	e.exec(t, `INSERT INTO person (id, household_id, display_name) VALUES ($1, $2, 'Partner')`, partner, e.hh)
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1001, "BEAUTY SHOP #1")
	b := e.txn(t, e.hh, e.card, "2026-03-09", -2000, "BEAUTY SHOP #2")
	e.categorise(t)

	// Mark one shared and remember it for the merchant.
	var x Txn
	e.do(t, "PATCH", "/api/transactions/"+a.String(), `{"shared":true,"rule":{"person":true}}`, 200, fresh(&x))
	if !x.Shared || x.PersonId != nil || x.PersonSource == nil || *x.PersonSource != PersonSourceUser || x.Review != nil {
		t.Fatalf("%+v", x)
	}
	// A person and shared together is a mistake; shared:false is not accepted.
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"shared":true,"personId":"%s"}`, e.me), 400, nil)
	e.do(t, "PATCH", "/api/transactions/"+a.String(), `{"shared":false}`, 400, nil)

	// The sibling follows the merchant's rule.
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+b.String(), "", 200, fresh(&x))
	if !x.Shared || x.PersonSource == nil || *x.PersonSource != PersonSourceRule {
		t.Fatalf("sibling should be shared by the rule: %+v", x)
	}
	var rules struct{ Rules []Rule }
	e.do(t, "GET", "/api/rules", "", 200, &rules)
	shared := 0
	for _, r := range rules.Rules {
		if r.Shared {
			shared++
		}
	}
	if shared != 1 {
		t.Fatalf("want one shared rule, got %d", shared)
	}

	// The person filter includes shared spending and shows that person's part.
	for _, who := range []uuid.UUID{e.me, partner} {
		p := e.list(t, "personId="+who.String())
		if !contains(p, a) || !contains(p, b) {
			t.Fatalf("shared spending must be in %s's view", who)
		}
		var sum int64
		for _, t := range p.Transactions {
			if t.PersonShareCents == nil {
				sum = -1 << 62
				break
			}
			sum += *t.PersonShareCents
		}
		if sum != p.SumCents {
			t.Fatalf("shares %d vs sum %d", sum, p.SumCents)
		}
	}
	mine := e.list(t, "personId="+e.me.String())
	theirs := e.list(t, "personId="+partner.String())
	if mine.SumCents+theirs.SumCents != -3001 {
		t.Fatalf("shares must add up to the exact total: %d + %d", mine.SumCents, theirs.SumCents)
	}
	if all := e.list(t, ""); all.SumCents != -3001 {
		t.Fatalf("household sum %d", all.SumCents)
	}

	// CSV export says Shared.
	rec := e.a.call(t, "GET", "/api/transactions/export", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), ",Shared,") {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}

	// Giving it to a person again removes the shared flag, and the rule keeps working.
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"personId":"%s"}`, partner), 200, fresh(&x))
	if x.Shared || x.PersonId == nil || *x.PersonId != partner {
		t.Fatalf("%+v", x)
	}
}

func TestAccountSharedDefault(t *testing.T) {
	e := newTxnEnv(t)
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "ANY SHOP")
	e.categorise(t)
	var x Txn
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if x.Shared || x.PersonId == nil || *x.PersonSource != PersonSourcePrimary {
		t.Fatalf("setup: %+v", x)
	}
	body := fmt.Sprintf(`{"name":"Card","kind":"credit","defaultShared":true,"holders":[{"personId":"%s","role":"primary"}]}`, e.me)
	var acct Account
	e.do(t, "PUT", "/api/accounts/"+e.card.String(), body, 200, &acct)
	if !acct.DefaultShared {
		t.Fatalf("%+v", acct)
	}
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if !x.Shared || x.PersonId != nil || *x.PersonSource != PersonSourceAccount {
		t.Fatalf("the account default should apply: %+v", x)
	}
	// What the user chose stays.
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"personId":"%s"}`, e.me), 200, fresh(&x))
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if x.Shared || *x.PersonSource != PersonSourceUser {
		t.Fatalf("%+v", x)
	}
}
