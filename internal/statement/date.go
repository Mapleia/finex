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

// Day is a row's posting date, or its date when it has none: the day
// statement periods are counted in.
func Day(date, posted time.Time) time.Time {
	if posted.IsZero() {
		return date
	}
	return posted
}

// CivilDate dates a printed year, month and day at UTC midnight. month is an
// English month name, short or full, in any case.
func CivilDate(year, month, day string) (time.Time, error) {
	for _, layout := range []string{"Jan 2 2006", "January 2 2006"} {
		if t, err := time.Parse(layout, month+" "+day+" "+year); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad date %q %q %q", month, day, year)
}

// YearlessDates dates a row's transaction and posting dates, each printed as
// a month and day without a year, with YearlessDate.
func YearlessDates(to time.Time, month1, day1, month2, day2 string) (date, posted time.Time, err error) {
	if date, err = YearlessDate(to, month1, day1); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if posted, err = YearlessDate(to, month2, day2); err != nil {
		return time.Time{}, time.Time{}, err
	}
	return date, posted, nil
}
