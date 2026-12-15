// Package parsers lists the statement formats finex supports. Registry is the
// only place parsers are listed; adding a format means adding it here.
package parsers

import (
	"finex/internal/parsers/amexpdf"
	"finex/internal/parsers/rbcchequing"
	"finex/internal/parsers/rbcqbo"
	"finex/internal/parsers/rbcvisa"
	"finex/internal/parsers/simplii"
	"finex/internal/parsers/simpliivisa"
	"finex/internal/parsers/wise"
	"finex/internal/parsers/wsactivities"
	"finex/internal/parsers/wscash"
	"finex/internal/statement"
)

// Registry returns a registry holding every supported parser:
//   - rbcvisa: RBC Visa credit card statements (PDF)
//   - rbcqbo: RBC chequing downloads (QBO)
//   - rbcchequing: RBC chequing and savings statements (PDF)
//   - wise: Wise balance statements (CSV), one currency per file
//   - simplii: Simplii chequing and savings statements (PDF)
//   - simpliivisa: Simplii Visa credit card statements (PDF)
//   - amexpdf: American Express card statements (PDF)
//   - wscash: Wealthsimple Cash monthly statements (PDF)
//   - wsactivities: Wealthsimple activities exports (CSV)
func Registry() *statement.Registry {
	var r statement.Registry
	r.Add(rbcvisa.Parser())
	r.Add(rbcqbo.Parser())
	r.Add(rbcchequing.Parser())
	r.Add(wise.Parser())
	r.Add(simplii.Parser())
	r.Add(simpliivisa.Parser())
	r.Add(amexpdf.Parser())
	r.Add(wscash.Parser())
	r.Add(wsactivities.Parser())
	return &r
}
