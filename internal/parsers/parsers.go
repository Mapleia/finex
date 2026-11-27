// Package parsers lists the statement formats finex supports. Registry is the
// only place parsers are listed; adding a format means adding it here.
package parsers

import (
	"finex/internal/parsers/rbcvisa"
	"finex/internal/parsers/wise"
	"finex/internal/statement"
)

// Registry returns a registry holding every supported parser:
//   - rbcvisa: RBC Visa credit card statements (PDF)
//   - wise: Wise balance statements (CSV), one currency per file
func Registry() *statement.Registry {
	var r statement.Registry
	r.Add(rbcvisa.Parser())
	r.Add(wise.Parser())
	return &r
}
