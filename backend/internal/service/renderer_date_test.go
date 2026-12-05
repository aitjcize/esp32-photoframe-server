package service

import (
	"testing"
	"time"
)

func TestPhotoDateFormat(t *testing.T) {
	taken := time.Date(2019, time.July, 4, 15, 30, 0, 0, time.UTC)
	cases := []struct {
		format string
		want   string
	}{
		{"", "Jul 04, 2019"}, // the default keeps the year
		{"02.01.2006", "04.07.2019"},
		{"2006-01-02", "2019-07-04"},
		{"Monday, January 02, 2006", "Thursday, July 04, 2019"},
	}
	for _, tc := range cases {
		if got := taken.Format(photoDateFormat(tc.format)); got != tc.want {
			t.Errorf("format %q: got %q, want %q", tc.format, got, tc.want)
		}
	}
	// Today's date keeps its own default.
	if dateFormat("") != "Mon, Jan 02" {
		t.Errorf("dateFormat default changed: %q", dateFormat(""))
	}
}

// A local wall-clock date shows its own day in every timezone; an instant is
// converted to the frame's.
func TestFormatPhotoDate(t *testing.T) {
	zones := []string{"America/New_York", "Pacific/Auckland", "Pacific/Kiritimati", "Pacific/Pago_Pago", "UTC", ""}
	for _, local := range []time.Time{
		time.Date(2024, 3, 5, 0, 0, 0, 0, time.UTC),   // a day-only date
		time.Date(2024, 3, 5, 23, 30, 0, 0, time.UTC), // late in the evening
		time.Date(1965, 7, 1, 0, 0, 0, 0, time.UTC),   // before 1970
	} {
		want := local.Format("2006-01-02")
		for _, tz := range zones {
			if got := formatPhotoDate(local, true, tz, "2006-01-02"); got != want {
				t.Errorf("local %v in %q = %s, want %s", local, tz, got, want)
			}
		}
	}

	instant := time.Date(2024, 3, 5, 23, 30, 0, 0, time.UTC)
	for tz, want := range map[string]string{
		"America/New_York": "2024-03-05", "Pacific/Auckland": "2024-03-06",
		"Pacific/Kiritimati": "2024-03-06", "UTC": "2024-03-05", "": "2024-03-05", "Not/AZone": "2024-03-05",
	} {
		if got := formatPhotoDate(instant, false, tz, "2006-01-02"); got != want {
			t.Errorf("instant in %q = %s, want %s", tz, got, want)
		}
	}
}
