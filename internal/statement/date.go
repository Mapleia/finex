package statement

import (
	"fmt"
	"time"
)

// YearlessDate dates a month and day printed without a year in a statement
// ending on to, at UTC midnight. month is an English month name, short or
// full, in any case ("Jan", "JAN", "January"). The year is to's, except that
// a month after to's month belongs to the year before: a December row in a
// statement closing in January lands in the earlier year.
func YearlessDate(to time.Time, month, day string) (time.Time, error) {
	for _, layout := range []string{"Jan 2", "January 2"} {
		// Parsed alone the year is 0, a leap year, so Feb 29 passes here
		// and is checked against the real year below.
		md, err := time.Parse(layout, month+" "+day)
		if err != nil {
			continue
		}
		year := to.Year()
		if md.Month() > to.Month() {
			year--
		}
		t := time.Date(year, md.Month(), md.Day(), 0, 0, 0, 0, time.UTC)
		if t.Day() != md.Day() {
			break
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("bad date %q %q", month, day)
}
