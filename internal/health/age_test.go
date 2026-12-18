package health

import (
	"errors"
	"testing"
	"time"
)

func testLocation(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	return loc
}

func TestAgeAt(t *testing.T) {
	loc := testLocation(t)
	cases := []struct {
		birth string
		at    string
		want  int
	}{
		{"2014-05-20", "2026-12-18", 12},
		{"2014-12-18", "2026-12-18", 12},
		{"2014-12-19", "2026-12-18", 11},
		{"2016-02-29", "2023-02-27", 6},
		{"2016-02-29", "2023-02-28", 7},
		{"2016-02-29", "2024-02-29", 8},
		{"2026-12-18", "2026-12-18", 0},
	}
	for _, tc := range cases {
		got, err := AgeAt(tc.birth, tc.at, loc)
		if err != nil {
			t.Fatalf("AgeAt(%s, %s) error: %v", tc.birth, tc.at, err)
		}
		if got != tc.want {
			t.Fatalf("AgeAt(%s, %s) = %d, want %d", tc.birth, tc.at, got, tc.want)
		}
	}
	if _, err := AgeAt("2026-12-19", "2026-12-18", loc); !errors.Is(err, ErrBeforeBirth) {
		t.Fatalf("expected ErrBeforeBirth, got %v", err)
	}
}

func TestMonthsAt(t *testing.T) {
	loc := testLocation(t)
	cases := []struct {
		birth string
		at    string
		want  int
	}{
		{"2014-05-20", "2026-12-18", 150},
		{"2014-05-20", "2026-12-20", 151},
		{"2020-01-31", "2020-02-29", 1},
		{"2016-02-29", "2023-02-28", 84},
		{"2026-12-18", "2026-12-18", 0},
	}
	for _, tc := range cases {
		got, err := MonthsAt(tc.birth, tc.at, loc)
		if err != nil {
			t.Fatalf("MonthsAt(%s, %s) error: %v", tc.birth, tc.at, err)
		}
		if got != tc.want {
			t.Fatalf("MonthsAt(%s, %s) = %d, want %d", tc.birth, tc.at, got, tc.want)
		}
	}
}

func TestAgeGroup(t *testing.T) {
	cases := []struct {
		age  int
		want string
	}{
		{0, AgeGroupChild},
		{18, AgeGroupChild},
		{19, AgeGroupYoung},
		{39, AgeGroupYoung},
		{40, AgeGroupMiddleAged},
		{80, AgeGroupMiddleAged},
	}
	for _, tc := range cases {
		if got := AgeGroup(tc.age); got != tc.want {
			t.Fatalf("AgeGroup(%d) = %s, want %s", tc.age, got, tc.want)
		}
	}
}
