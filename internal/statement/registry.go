package statement

import "fmt"

// Registry holds the known parsers in registration order. The zero value is
// ready to use.
type Registry struct {
	parsers []Parser
}

// Add registers p. It panics if a parser with the same ID is already
// registered, since that is a programming error.
func (r *Registry) Add(p Parser) {
	if _, ok := r.ByID(p.ID); ok {
		panic(fmt.Sprintf("statement: duplicate parser ID %q", p.ID))
	}
	r.parsers = append(r.parsers, p)
}

// ByID returns the parser with the given ID.
func (r *Registry) ByID(id string) (Parser, bool) {
	for _, p := range r.parsers {
		if p.ID == id {
			return p, true
		}
	}
	return Parser{}, false
}

// All returns the parsers in registration order.
func (r *Registry) All() []Parser {
	return append([]Parser(nil), r.parsers...)
}

// Detect picks the parser with the highest confidence for f. Two parsers tied
// at the highest confidence give ErrAmbiguous. If none claims the file, the
// error is an *UnsupportedError carrying the first Reject hint, if any.
func (r *Registry) Detect(f File) (Parser, Confidence, error) {
	var best Parser
	bestConf := None
	tied := false
	for _, p := range r.parsers {
		c := p.Detect(f)
		switch {
		case c > bestConf:
			best, bestConf, tied = p, c, false
		case c == bestConf && c > None:
			tied = true
		}
	}
	if bestConf == None {
		return Parser{}, None, &UnsupportedError{Hint: r.rejectHint(f)}
	}
	if tied {
		return Parser{}, bestConf, ErrAmbiguous
	}
	return best, bestConf, nil
}

// rejectHint returns the first non-empty hint from the parsers' Reject funcs.
func (r *Registry) rejectHint(f File) string {
	for _, p := range r.parsers {
		if p.Reject == nil {
			continue
		}
		if hint := p.Reject(f); hint != "" {
			return hint
		}
	}
	return ""
}
