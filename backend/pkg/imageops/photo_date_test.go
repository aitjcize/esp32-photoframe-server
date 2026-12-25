package imageops

import "testing"

func TestParsePhotoDateOnlyAcceptsExplicitCaptureTime(t *testing.T) {
	for _, value := range []string{"2020-06-07T23:59:58Z", "2020-06-07T23:59:58+13:00"} {
		got, err := ParsePhotoDate(value)
		if err != nil || got == nil || got.Day() != 7 {
			t.Fatalf("valid capture date %q: %v, %v", value, got, err)
		}
	}
	got, err := ParsePhotoDate("")
	if err != nil || got != nil {
		t.Fatal("an absent capture date must stay absent")
	}
	for _, value := range []string{"today", "2020-02-31T12:00:00Z", "2020-06-07", "0000-01-01T00:00:00Z"} {
		if _, err := ParsePhotoDate(value); err == nil {
			t.Fatalf("accepted invented/invalid capture time %q", value)
		}
	}
}
