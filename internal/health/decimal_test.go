package health

import "testing"

func TestParseDecimal(t *testing.T) {
	cases := []struct {
		raw      string
		decimals int
		want     int64
		ok       bool
	}{
		{"150.2", 1, 150_200_000, true},
		{"113.51", 2, 113_510_000, true},
		{"4", 0, 4_000_000, true},
		{" 62.7 ", 1, 62_700_000, true},
		{"0.05", 2, 50_000, true},
		{"", 1, 0, false},
		{"1.", 1, 0, false},
		{".5", 1, 0, false},
		{"1.23", 1, 0, false},
		{"1e3", 1, 0, false},
		{"-1", 1, 0, false},
		{"1,5", 1, 0, false},
	}
	for _, tc := range cases {
		got, err := ParseDecimal(tc.raw, tc.decimals)
		if tc.ok {
			if err != nil {
				t.Fatalf("ParseDecimal(%q, %d) unexpected error: %v", tc.raw, tc.decimals, err)
			}
			if got != tc.want {
				t.Fatalf("ParseDecimal(%q, %d) = %d, want %d", tc.raw, tc.decimals, got, tc.want)
			}
			continue
		}
		if err == nil {
			t.Fatalf("ParseDecimal(%q, %d) expected error, got %d", tc.raw, tc.decimals, got)
		}
	}
}

func TestFormatDecimal(t *testing.T) {
	cases := []struct {
		scaled   int64
		decimals int
		want     string
	}{
		{150_200_000, 1, "150.2"},
		{113_510_000, 2, "113.51"},
		{4_000_000, 0, "4"},
		{113_515_000, 2, "113.52"},
		{113_505_000, 2, "113.51"},
	}
	for _, tc := range cases {
		if got := FormatDecimal(tc.scaled, tc.decimals); got != tc.want {
			t.Fatalf("FormatDecimal(%d, %d) = %q, want %q", tc.scaled, tc.decimals, got, tc.want)
		}
	}
}

func TestRoundHalfUpTo(t *testing.T) {
	cases := []struct {
		scaled   int64
		decimals int
		want     int64
	}{
		{1_250_000, 1, 1_300_000},
		{1_240_000, 1, 1_200_000},
		{18_750_000, 1, 18_800_000},
		{18_740_000, 1, 18_700_000},
		{18_750_000, 6, 18_750_000},
	}
	for _, tc := range cases {
		if got := RoundHalfUpTo(tc.scaled, tc.decimals); got != tc.want {
			t.Fatalf("RoundHalfUpTo(%d, %d) = %d, want %d", tc.scaled, tc.decimals, got, tc.want)
		}
	}
}

func TestDecimalDigits(t *testing.T) {
	cases := []struct {
		raw  string
		want int
		ok   bool
	}{
		{"4", 0, true},
		{"4.8", 1, true},
		{"113.51", 2, true},
		{"", 0, false},
		{"4.", 0, false},
		{"a.b", 0, false},
	}
	for _, tc := range cases {
		got, ok := DecimalDigits(tc.raw)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("DecimalDigits(%q) = %d, %v; want %d, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}
