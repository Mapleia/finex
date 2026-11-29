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
