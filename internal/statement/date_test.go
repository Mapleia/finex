package statement

import (
	"testing"
	"time"
)

func TestYearlessDate(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	tests := []struct {
		name       string
		to         time.Time
		month, day string
		want       time.Time
		wantErr    bool
	}{
		{"same month", day(2024, 5, 13), "Apr", "14", day(2024, 4, 14), false},
		{"december in a january statement", day(2024, 1, 14), "Dec", "15", day(2023, 12, 15), false},
		{"january in a january statement", day(2024, 1, 14), "Jan", "2", day(2024, 1, 2), false},
		{"full month name", day(2024, 1, 31), "December", "31", day(2023, 12, 31), false},
		{"upper case", day(2024, 3, 31), "MAR", "05", day(2024, 3, 5), false},
		{"leap day in the year before", day(2025, 1, 31), "Feb", "29", day(2024, 2, 29), false},
		{"leap day in a common year", day(2025, 3, 31), "Feb", "29", time.Time{}, true},
		{"invalid day", day(2024, 5, 13), "Apr", "31", time.Time{}, true},
		{"unknown month", day(2024, 5, 13), "Foo", "1", time.Time{}, true},
		{"empty", day(2024, 5, 13), "", "", time.Time{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := YearlessDate(tt.to, tt.month, tt.day)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !got.Equal(tt.want) || got.Location() != time.UTC {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCivilDate(t *testing.T) {
	tests := []struct {
		name, year, month, day string
		want                   time.Time
		wantErr                bool
	}{
		{"short", "2024", "Apr", "5", time.Date(2024, 4, 5, 0, 0, 0, 0, time.UTC), false},
		{"upper case, padded day", "2024", "JAN", "05", time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC), false},
		{"full name", "2023", "December", "31", time.Date(2023, 12, 31, 0, 0, 0, 0, time.UTC), false},
		{"leap day", "2024", "Feb", "29", time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), false},
		{"leap day in a common year", "2023", "Feb", "29", time.Time{}, true},
		{"unknown month", "2024", "Foo", "1", time.Time{}, true},
		{"empty", "", "", "", time.Time{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CivilDate(tt.year, tt.month, tt.day)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !got.Equal(tt.want) || got.Location() != time.UTC {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestYearlessDates(t *testing.T) {
	to := time.Date(2024, 1, 14, 0, 0, 0, 0, time.UTC)
	date, posted, err := YearlessDates(to, "Dec", "30", "Jan", "2")
	if err != nil || !date.Equal(time.Date(2023, 12, 30, 0, 0, 0, 0, time.UTC)) || !posted.Equal(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v, %v, %v", date, posted, err)
	}
	if _, _, err := YearlessDates(to, "Foo", "1", "Jan", "2"); err == nil {
		t.Error("bad first date gave no error")
	}
	if _, _, err := YearlessDates(to, "Jan", "1", "Foo", "2"); err == nil {
		t.Error("bad second date gave no error")
	}
}

func TestDay(t *testing.T) {
	date := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	posted := time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)
	if got := Day(date, posted); !got.Equal(posted) {
		t.Errorf("Day with posted = %v, want %v", got, posted)
	}
	if got := Day(date, time.Time{}); !got.Equal(date) {
		t.Errorf("Day without posted = %v, want %v", got, date)
	}
}
