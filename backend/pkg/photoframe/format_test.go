package photoframe

import "testing"

func TestNegotiateFormat(t *testing.T) {
	tests := []struct {
		accept, version, want string
	}{
		// What firmware 2.26+ sends
		{"application/x-epdgz, image/png;q=0.9, image/jpeg;q=0.8, image/bmp;q=0.5", "", FormatEPDGZ},
		// A client asking for one format gets it, whatever the firmware
		{"image/png", "2.25.0", FormatPNG},
		{"application/x-epdgz", "", FormatEPDGZ},
		{"Application/X-EPDGZ", "2.5.0", FormatEPDGZ},
		{"image/*", "2.25.0", FormatPNG},
		// The higher q wins; epdgz on a tie
		{"application/x-epdgz;q=0.5, image/png", "", FormatPNG},
		{"image/png, application/x-epdgz", "", FormatEPDGZ},
		{"image/png;q=0.8, image/*;q=1, application/x-epdgz;q=0.9", "", FormatEPDGZ},
		// No Accept, or one that names neither: the firmware version decides
		{"", "2.25.0", FormatEPDGZ},
		{"", "2.5.0", FormatPNG},
		{"", "", FormatPNG},
		{"*/*", "2.25.0", FormatEPDGZ},
		{"*/*", "", FormatPNG},
		{"image/jpeg", "", FormatPNG},
		{"image/png;q=0", "dev-abc123", FormatEPDGZ},
		// A refused epdgz is never sent
		{"application/x-epdgz;q=0", "2.25.0", FormatPNG},
		{"application/x-epdgz;q=0, image/png;q=0", "2.25.0", FormatPNG},
		// A q that doesn't parse counts as 1
		{"image/png;q=x", "2.25.0", FormatPNG},
	}
	for _, tt := range tests {
		if got := NegotiateFormat(tt.accept, tt.version); got != tt.want {
			t.Errorf("NegotiateFormat(%q, %q) = %q, want %q", tt.accept, tt.version, got, tt.want)
		}
	}
}
