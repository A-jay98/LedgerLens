// Command fixtures writes the made-up Amex statements the end-to-end test
// uploads. Nothing here comes from a real statement.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/a-jay98/ledgerlens/internal/statement/statementtest"
)

const head = `American Express Canada
Account Ending 1-23456
Opening Date %s   Closing Date %s
Previous Balance                         %s
Less Payments                            %s
Plus Purchases                           %s
Equals New Balance                       %s
Your Transactions
Transaction Posting
Date Date Details Amount ($)
`

func main() {
	dir := os.Args[1]
	files := map[string]string{
		"amex-2026-10.pdf": fmt.Sprintf(head, "Oct 1, 2026", "Oct 31, 2026", "$0.00", "$0.00", "$417.36", "$397.36") + `New Transactions for CARDMEMBER ONE
Oct 3   Oct 4   GROCERY MART 123
                BURLINGTON ON                      120.50
Oct 8   Oct 9   SQ *COFFEE HOUSE                     6.75
Oct 12  Oct 13  NETFLIX.COM                         16.99
Oct 20  Oct 26  EXPEDIA TRAVEL CA                  273.12
Oct 28  Oct 29  REFUND STORE                       -20.00
Total of New Transactions for CARDMEMBER ONE      397.36
`,
		"amex-2026-11.pdf": fmt.Sprintf(head, "Nov 1, 2026", "Nov 30, 2026", "$397.36", "-$397.36", "$237.39", "$237.39") + `New Payments
Nov 5   Nov 5   PAYMENT RECEIVED - THANK YOU
                Reference 12345
                                                  -397.36
Total of Payment Activity                         -397.36

New Transactions for CARDMEMBER ONE
Nov 2   Nov 3   GROCERY MART 456
                BURLINGTON ON                       98.20
Nov 9   Nov 10  SQ *COFFEE HOUSE                     5.50
Nov 12  Nov 13  NETFLIX.COM                         16.99
Nov 18  Nov 19  GAS STATION 77 OAKVILLE ON          62.40
Nov 24  Nov 25  RESTAURANT BISTRO                   54.30
Total of New Transactions for CARDMEMBER ONE      237.39
`,
		// Lines and section total agree with each other, but the printed new
		// balance does not: the balance gate must hold this back.
		"amex-2026-12-unbalanced.pdf": fmt.Sprintf(head, "Dec 1, 2026", "Dec 31, 2026", "$237.39", "$0.00", "$80.00", "$400.00") + `New Transactions for CARDMEMBER ONE
Dec 4   Dec 5   GROCERY MART 789
                BURLINGTON ON                       80.00
Total of New Transactions for CARDMEMBER ONE       80.00
`,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), statementtest.PDF(text), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
