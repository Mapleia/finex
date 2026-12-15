package export

import (
	"encoding/csv"
	"io"
	"strings"

	"finex/internal/money"
)

// YNAB is the CSV layout YNAB's file import accepts. YNAB imports no
// categories or labels.
var YNAB = Format{
	ID: "ynab", Name: "YNAB",
	Steps: []string{
		`Choose the YNAB account for "{wallet}".`,
		"YNAB matches the columns itself; check that each one lands on its field:",
		"Date → Date (format Year-Month-Day)",
		"Payee → Payee",
		"Memo → Memo",
		"Outflow → Outflow",
		"Inflow → Inflow",
		"YNAB imports no categories or labels; set them in YNAB after the import.",
	},
	Write: writeYNAB,
}

// writeYNAB writes YNAB's CSV. A negative amount goes in Outflow without its
// sign; zero and positive amounts go in Inflow.
func writeYNAB(w io.Writer, rows []Row, decimals int) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"Date", "Payee", "Memo", "Outflow", "Inflow"}); err != nil {
		return err
	}
	for _, r := range rows {
		amount := money.Format(r.Amount, decimals)
		out, in := "", amount
		if r.Amount < 0 {
			out, in = strings.TrimPrefix(amount, "-"), ""
		}
		if err := cw.Write([]string{r.Date.Format("2006-01-02"), r.Payee, r.Note, out, in}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
