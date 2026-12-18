package health

import "testing"

func TestLoadStandards(t *testing.T) {
	standards, err := LoadStandards()
	if err != nil {
		t.Fatalf("load standards: %v", err)
	}
	if standards.Manifest.Version != "2026.12.18" {
		t.Fatalf("unexpected manifest version %q", standards.Manifest.Version)
	}
	for _, key := range []string{"height_for_age", "bmi_for_age", "bp_age_height"} {
		meta, ok := standards.Manifest.Tables[key]
		if !ok {
			t.Fatalf("manifest missing table %s", key)
		}
		if meta.Version != "1.0.0" {
			t.Fatalf("table %s version = %q, want 1.0.0", key, meta.Version)
		}
	}
}

func TestLookupHeight(t *testing.T) {
	standards, err := LoadStandards()
	if err != nil {
		t.Fatalf("load standards: %v", err)
	}
	row, ok := standards.LookupHeight("male", 84)
	if !ok {
		t.Fatal("expected 7-year height row")
	}
	if row.LowThreshold != "113.51" || row.HighThreshold != "137.46" || row.P3 != nil {
		t.Fatalf("unexpected 7-year row: %+v", row)
	}
	row, ok = standards.LookupHeight("female", 0)
	if !ok || row.LowThreshold != "46.8" {
		t.Fatalf("unexpected 0-month female row: %+v ok=%v", row, ok)
	}
	row, ok = standards.LookupHeight("male", 227)
	if !ok || row.LowThreshold != "158.81" {
		t.Fatalf("unexpected 18-year row: %+v ok=%v", row, ok)
	}
	if _, ok := standards.LookupHeight("male", 228); ok {
		t.Fatal("expected no row for 228 months")
	}
}

func TestLookupBMI(t *testing.T) {
	standards, err := LoadStandards()
	if err != nil {
		t.Fatalf("load standards: %v", err)
	}
	row, ok := standards.LookupBMI("male", 83)
	if !ok || row.UnderweightBelow != "13.0" {
		t.Fatalf("unexpected 83-month row: %+v ok=%v", row, ok)
	}
	row, ok = standards.LookupBMI("male", 84)
	if !ok || row.UnderweightBelow != "14.0" || row.OverweightMin != "17.0" || row.ObesityMin != "18.7" {
		t.Fatalf("unexpected 84-month row: %+v ok=%v", row, ok)
	}
	if _, ok := standards.LookupBMI("male", 216); ok {
		t.Fatal("expected no BMI row for 216 months")
	}
}

func TestLookupBloodPressure(t *testing.T) {
	standards, err := LoadStandards()
	if err != nil {
		t.Fatalf("load standards: %v", err)
	}
	row, ok := standards.LookupBloodPressure("male", 3, 90)
	if !ok || row.HeightRangeText != "<96" || row.SBP.P95 != "102" {
		t.Fatalf("unexpected first row: %+v ok=%v", row, ok)
	}
	row, ok = standards.LookupBloodPressure("male", 3, 96)
	if !ok || row.HeightRangeText != "96~97" {
		t.Fatalf("unexpected second row: %+v ok=%v", row, ok)
	}
	row, ok = standards.LookupBloodPressure("male", 3, 200)
	if !ok || row.HeightRangeText != "≥109" {
		t.Fatalf("unexpected last row: %+v ok=%v", row, ok)
	}
	if _, ok := standards.LookupBloodPressure("male", 2, 100); ok {
		t.Fatal("expected no row for age 2")
	}
	if _, ok := standards.LookupBloodPressure("male", 18, 170); ok {
		t.Fatal("expected no row for age 18")
	}
}
