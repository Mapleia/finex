package statement

import (
	"fmt"
	"regexp"
	"slices"
)

// Agreed returns re's match in text, or nil when there is none. Matches whose
// captured groups differ are an error: the statement would read more than one
// way. label names the value in the error, which quotes none of the text.
func Agreed(text string, re *regexp.Regexp, label string) ([]string, error) {
	all := re.FindAllStringSubmatch(text, -1)
	if len(all) == 0 {
		return nil, nil
	}
	for _, m := range all[1:] {
		if !slices.Equal(m[1:], all[0][1:]) {
			return nil, fmt.Errorf("%s is printed with different values", label)
		}
	}
	return all[0], nil
}

// Only returns re's match in text, like Agreed, and fails when there is none.
func Only(text string, re *regexp.Regexp, label string) ([]string, error) {
	m, err := Agreed(text, re, label)
	if err == nil && m == nil {
		err = fmt.Errorf("no %s", label)
	}
	return m, err
}
