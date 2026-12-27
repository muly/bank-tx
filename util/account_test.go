package util

import "testing"

func TestMaskAccount(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"   ", ""},
		{"4400 1234 5678 9012", "XXXX-9012"},
		{"4400-1234-5678-9012", "XXXX-9012"},
		{"4400123456789012", "XXXX-9012"},
		{"4810 0000 1234", "XXXX-1234"},
		{"123-4567890", "XXXX-7890"},
		{"12345678901234", "XXXX-1234"},
		{"xxxx xxxx xxxx 1234", "XXXX-1234"},
		{"**** **** **** 5678", "XXXX-5678"},
		{"XXXX-1234", "XXXX-1234"},
		{"1234", "XXXX-1234"},
		{"12", "XXXX-12"},
	}
	for _, c := range cases {
		if got := MaskAccount(c.in); got != c.want {
			t.Errorf("MaskAccount(%q) = %q, want %q", c.in, got, c.want)
		}
		// Masking is idempotent.
		if got := MaskAccount(MaskAccount(c.in)); got != c.want {
			t.Errorf("MaskAccount twice (%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
