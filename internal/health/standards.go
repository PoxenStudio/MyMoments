package health

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

//go:embed standards/*.json
var standardsFS embed.FS

// TableMeta 是标准表清单中的一个只读表。
type TableMeta struct {
	File          string   `json:"file"`
	Version       string   `json:"version"`
	SHA256        string   `json:"sha256"`
	EffectiveDate string   `json:"effectiveDate"`
	Sources       []string `json:"sources"`
}

// Manifest 是标准表清单。
type Manifest struct {
	Version       string               `json:"version"`
	EffectiveDate string               `json:"effectiveDate"`
	Source        string               `json:"source"`
	Tables        map[string]TableMeta `json:"tables"`
}

// HeightRow 是年龄别身高标准行。
type HeightRow struct {
	Sex                   string  `json:"sex"`
	AgeMinMonths          int     `json:"ageMinMonths"`
	AgeMaxMonthsExclusive int     `json:"ageMaxMonthsExclusive"`
	AgeLabel              string  `json:"ageLabel"`
	P3                    *string `json:"p3"`
	P97                   *string `json:"p97"`
	Minus3SD              *string `json:"minus3sd"`
	Minus2SD              *string `json:"minus2sd"`
	Median                string  `json:"median"`
	Plus2SD               *string `json:"plus2sd"`
	Plus3SD               *string `json:"plus3sd"`
	LowThreshold          string  `json:"lowThreshold"`
	HighThreshold         string  `json:"highThreshold"`
	ThresholdBasis        string  `json:"thresholdBasis"`
	Source                string  `json:"source"`
}

// BMIRow 是年龄别 BMI 标准界值行。
type BMIRow struct {
	Sex                   string `json:"sex"`
	AgeMinMonths          int    `json:"ageMinMonths"`
	AgeMaxMonthsExclusive int    `json:"ageMaxMonthsExclusive"`
	AgeLabel              string `json:"ageLabel"`
	UnderweightBelow      string `json:"underweightBelow"`
	OverweightMin         string `json:"overweightMin"`
	ObesityMin            string `json:"obesityMin"`
	Source                string `json:"source"`
}

// BPVals 是一行血压参照的四个百分位。
type BPVals struct {
	P50 string `json:"p50"`
	P90 string `json:"p90"`
	P95 string `json:"p95"`
	P99 string `json:"p99"`
}

// BPRow 是年龄别与身高别儿童血压参照行。
type BPRow struct {
	Sex             string `json:"sex"`
	AgeYears        int    `json:"ageYears"`
	HeightMinCm     *int   `json:"heightMinCm"`
	HeightMaxCm     *int   `json:"heightMaxCm"`
	HeightRangeText string `json:"heightRangeText"`
	SBP             BPVals `json:"sbp"`
	DBP             BPVals `json:"dbp"`
	Source          string `json:"source"`
}

type heightFile struct {
	TableKey string      `json:"tableKey"`
	Version  string      `json:"version"`
	Rows     []HeightRow `json:"rows"`
}

type bmiFile struct {
	TableKey string   `json:"tableKey"`
	Version  string   `json:"version"`
	Rows     []BMIRow `json:"rows"`
}

type bpFile struct {
	TableKey string  `json:"tableKey"`
	Version  string  `json:"version"`
	Rows     []BPRow `json:"rows"`
}

// Standards 是启动时加载并校验通过的只读标准表集合。
type Standards struct {
	Manifest   Manifest
	heightRows map[string][]HeightRow
	bmiRows    map[string][]BMIRow
	bpRows     map[string]map[int][]BPRow
}

// LoadStandards 加载内嵌标准表并校验清单、校验和、覆盖与阈值顺序。
func LoadStandards() (*Standards, error) {
	raw, err := standardsFS.ReadFile("standards/manifest.json")
	if err != nil {
		return nil, fmt.Errorf("read standards manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("parse standards manifest: %w", err)
	}
	if strings.TrimSpace(manifest.Version) == "" || strings.TrimSpace(manifest.Source) == "" {
		return nil, fmt.Errorf("standards manifest missing version or source")
	}
	s := &Standards{Manifest: manifest, heightRows: map[string][]HeightRow{}, bmiRows: map[string][]BMIRow{}, bpRows: map[string]map[int][]BPRow{}}
	if err := s.loadHeight(); err != nil {
		return nil, err
	}
	if err := s.loadBMI(); err != nil {
		return nil, err
	}
	if err := s.loadBloodPressure(); err != nil {
		return nil, err
	}
	return s, nil
}

func loadTableBytes(key string, manifest Manifest) ([]byte, string, error) {
	meta, ok := manifest.Tables[key]
	if !ok {
		return nil, "", fmt.Errorf("standards manifest missing table %s", key)
	}
	if strings.TrimSpace(meta.File) == "" || strings.TrimSpace(meta.Version) == "" || len(meta.Sources) == 0 {
		return nil, "", fmt.Errorf("standards table %s missing file, version or sources", key)
	}
	if strings.TrimSpace(meta.SHA256) == "" {
		return nil, "", fmt.Errorf("standards table %s missing sha256", key)
	}
	raw, err := standardsFS.ReadFile("standards/" + meta.File)
	if err != nil {
		return nil, "", fmt.Errorf("read standards table %s: %w", key, err)
	}
	sum := sha256.Sum256(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")))
	if !strings.EqualFold(hex.EncodeToString(sum[:]), meta.SHA256) {
		return nil, "", fmt.Errorf("standards table %s checksum mismatch", key)
	}
	return raw, meta.Version, nil
}

func (s *Standards) loadHeight() error {
	raw, version, err := loadTableBytes("height_for_age", s.Manifest)
	if err != nil {
		return err
	}
	var file heightFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("parse height_for_age: %w", err)
	}
	if file.TableKey != "height_for_age" || file.Version != version {
		return fmt.Errorf("height_for_age table key or version mismatch")
	}
	ranges := make([]monthRange, 0, len(file.Rows))
	for _, row := range file.Rows {
		if row.Sex != "male" && row.Sex != "female" {
			return fmt.Errorf("height_for_age invalid sex %q", row.Sex)
		}
		if row.AgeMinMonths < 0 || row.AgeMaxMonthsExclusive <= row.AgeMinMonths {
			return fmt.Errorf("height_for_age invalid age range %d-%d", row.AgeMinMonths, row.AgeMaxMonthsExclusive)
		}
		low, err := checkDecimal(row.LowThreshold, 1, 2)
		if err != nil {
			return fmt.Errorf("height_for_age lowThreshold %q: %w", row.LowThreshold, err)
		}
		median, err := checkDecimal(row.Median, 1, 2)
		if err != nil {
			return fmt.Errorf("height_for_age median %q: %w", row.Median, err)
		}
		high, err := checkDecimal(row.HighThreshold, 1, 2)
		if err != nil {
			return fmt.Errorf("height_for_age highThreshold %q: %w", row.HighThreshold, err)
		}
		if low > median || median > high {
			return fmt.Errorf("height_for_age threshold order broken at %s %s", row.Sex, row.AgeLabel)
		}
		for _, optional := range []*string{row.P3, row.P97, row.Minus3SD, row.Minus2SD, row.Plus2SD, row.Plus3SD} {
			if optional == nil {
				continue
			}
			if _, err := checkDecimal(*optional, 1, 2); err != nil {
				return fmt.Errorf("height_for_age optional value %q: %w", *optional, err)
			}
		}
		ranges = append(ranges, monthRange{sex: row.Sex, min: row.AgeMinMonths, max: row.AgeMaxMonthsExclusive})
	}
	if err := checkMonthCoverage("height_for_age", ranges, 0, 228); err != nil {
		return err
	}
	for _, row := range file.Rows {
		s.heightRows[row.Sex] = append(s.heightRows[row.Sex], row)
	}
	for sex := range s.heightRows {
		rows := s.heightRows[sex]
		sort.Slice(rows, func(i, j int) bool { return rows[i].AgeMinMonths < rows[j].AgeMinMonths })
		s.heightRows[sex] = rows
	}
	return nil
}

func (s *Standards) loadBMI() error {
	raw, version, err := loadTableBytes("bmi_for_age", s.Manifest)
	if err != nil {
		return err
	}
	var file bmiFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("parse bmi_for_age: %w", err)
	}
	if file.TableKey != "bmi_for_age" || file.Version != version {
		return fmt.Errorf("bmi_for_age table key or version mismatch")
	}
	ranges := make([]monthRange, 0, len(file.Rows))
	for _, row := range file.Rows {
		if row.Sex != "male" && row.Sex != "female" {
			return fmt.Errorf("bmi_for_age invalid sex %q", row.Sex)
		}
		if row.AgeMinMonths < 0 || row.AgeMaxMonthsExclusive <= row.AgeMinMonths {
			return fmt.Errorf("bmi_for_age invalid age range %d-%d", row.AgeMinMonths, row.AgeMaxMonthsExclusive)
		}
		under, err := checkDecimal(row.UnderweightBelow, 1, 1)
		if err != nil {
			return fmt.Errorf("bmi_for_age underweightBelow %q: %w", row.UnderweightBelow, err)
		}
		over, err := checkDecimal(row.OverweightMin, 1, 1)
		if err != nil {
			return fmt.Errorf("bmi_for_age overweightMin %q: %w", row.OverweightMin, err)
		}
		obese, err := checkDecimal(row.ObesityMin, 1, 1)
		if err != nil {
			return fmt.Errorf("bmi_for_age obesityMin %q: %w", row.ObesityMin, err)
		}
		if under > over || over >= obese {
			return fmt.Errorf("bmi_for_age threshold order broken at %s %s", row.Sex, row.AgeLabel)
		}
		ranges = append(ranges, monthRange{sex: row.Sex, min: row.AgeMinMonths, max: row.AgeMaxMonthsExclusive})
	}
	if err := checkMonthCoverage("bmi_for_age", ranges, 0, 216); err != nil {
		return err
	}
	for _, row := range file.Rows {
		s.bmiRows[row.Sex] = append(s.bmiRows[row.Sex], row)
	}
	for sex := range s.bmiRows {
		rows := s.bmiRows[sex]
		sort.Slice(rows, func(i, j int) bool { return rows[i].AgeMinMonths < rows[j].AgeMinMonths })
		s.bmiRows[sex] = rows
	}
	return nil
}

func (s *Standards) loadBloodPressure() error {
	raw, version, err := loadTableBytes("bp_age_height", s.Manifest)
	if err != nil {
		return err
	}
	var file bpFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("parse bp_age_height: %w", err)
	}
	if file.TableKey != "bp_age_height" || file.Version != version {
		return fmt.Errorf("bp_age_height table key or version mismatch")
	}
	for _, row := range file.Rows {
		if row.Sex != "male" && row.Sex != "female" {
			return fmt.Errorf("bp_age_height invalid sex %q", row.Sex)
		}
		if row.AgeYears < 3 || row.AgeYears > 17 {
			return fmt.Errorf("bp_age_height invalid age %d", row.AgeYears)
		}
		for _, vals := range [][]string{
			{row.SBP.P50, row.SBP.P90, row.SBP.P95, row.SBP.P99},
			{row.DBP.P50, row.DBP.P90, row.DBP.P95, row.DBP.P99},
		} {
			parsed := make([]int64, 0, len(vals))
			for _, v := range vals {
				n, err := checkDecimal(v, 0, 0)
				if err != nil {
					return fmt.Errorf("bp_age_height value %q: %w", v, err)
				}
				parsed = append(parsed, n)
			}
			for i := 1; i < len(parsed); i++ {
				if parsed[i] < parsed[i-1] {
					return fmt.Errorf("bp_age_height percentile order broken at %s %d岁 %s", row.Sex, row.AgeYears, row.HeightRangeText)
				}
			}
		}
		if s.bpRows[row.Sex] == nil {
			s.bpRows[row.Sex] = map[int][]BPRow{}
		}
		s.bpRows[row.Sex][row.AgeYears] = append(s.bpRows[row.Sex][row.AgeYears], row)
	}
	for _, sex := range []string{"male", "female"} {
		byAge := s.bpRows[sex]
		if byAge == nil {
			return fmt.Errorf("bp_age_height missing sex %s", sex)
		}
		for age := 3; age <= 17; age++ {
			rows := byAge[age]
			if len(rows) != 7 {
				return fmt.Errorf("bp_age_height %s %d岁 expected 7 height ranges, got %d", sex, age, len(rows))
			}
			sort.Slice(rows, func(i, j int) bool {
				if rows[i].HeightMinCm == nil {
					return rows[j].HeightMinCm != nil
				}
				if rows[j].HeightMinCm == nil {
					return false
				}
				return *rows[i].HeightMinCm < *rows[j].HeightMinCm
			})
			if rows[0].HeightMinCm != nil || rows[len(rows)-1].HeightMaxCm != nil {
				return fmt.Errorf("bp_age_height %s %d岁 height ranges not open-ended", sex, age)
			}
			for i, row := range rows {
				if row.HeightMinCm != nil && row.HeightMaxCm != nil && *row.HeightMinCm > *row.HeightMaxCm {
					return fmt.Errorf("bp_age_height %s %d岁 invalid height range", sex, age)
				}
				if i == 0 {
					continue
				}
				prev := rows[i-1]
				if prev.HeightMaxCm == nil || row.HeightMinCm == nil || *row.HeightMinCm != *prev.HeightMaxCm+1 {
					return fmt.Errorf("bp_age_height %s %d岁 height ranges not continuous at %s", sex, age, row.HeightRangeText)
				}
			}
			byAge[age] = rows
		}
	}
	return nil
}

type monthRange struct {
	sex string
	min int
	max int
}

func checkMonthCoverage(table string, ranges []monthRange, minMonths, maxMonths int) error {
	bySex := map[string][]monthRange{}
	for _, r := range ranges {
		bySex[r.sex] = append(bySex[r.sex], r)
	}
	if len(bySex) != 2 {
		return fmt.Errorf("%s must cover male and female, got %d sexes", table, len(bySex))
	}
	for sex, list := range bySex {
		sort.Slice(list, func(i, j int) bool { return list[i].min < list[j].min })
		if list[0].min != minMonths {
			return fmt.Errorf("%s %s starts at %d, want %d", table, sex, list[0].min, minMonths)
		}
		for i := 1; i < len(list); i++ {
			if list[i].min != list[i-1].max {
				return fmt.Errorf("%s %s gap or overlap at month %d", table, sex, list[i].min)
			}
		}
		if list[len(list)-1].max != maxMonths {
			return fmt.Errorf("%s %s ends at %d, want %d", table, sex, list[len(list)-1].max, maxMonths)
		}
	}
	return nil
}

func checkDecimal(raw string, minDigits, maxDigits int) (int64, error) {
	digits, ok := DecimalDigits(raw)
	if !ok || digits < minDigits || digits > maxDigits {
		return 0, ErrInvalidDecimal
	}
	return ParseDecimal(raw, maxDigits)
}

// TableKeys 返回清单中已加载的标准表键，按名称排序。
func (s *Standards) TableKeys() []string {
	keys := make([]string, 0, len(s.Manifest.Tables))
	for key := range s.Manifest.Tables {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// LookupHeight 按性别与完成月龄取身高标准行。
func (s *Standards) LookupHeight(sex string, months int) (HeightRow, bool) {
	rows := s.heightRows[sex]
	idx := sort.Search(len(rows), func(i int) bool { return rows[i].AgeMinMonths > months }) - 1
	if idx < 0 {
		return HeightRow{}, false
	}
	row := rows[idx]
	if months >= row.AgeMaxMonthsExclusive {
		return HeightRow{}, false
	}
	return row, true
}

// LookupBMI 按性别与完成月龄取 BMI 标准界值行。
func (s *Standards) LookupBMI(sex string, months int) (BMIRow, bool) {
	rows := s.bmiRows[sex]
	idx := sort.Search(len(rows), func(i int) bool { return rows[i].AgeMinMonths > months }) - 1
	if idx < 0 {
		return BMIRow{}, false
	}
	row := rows[idx]
	if months >= row.AgeMaxMonthsExclusive {
		return BMIRow{}, false
	}
	return row, true
}

// LookupBloodPressure 按性别、周岁与取整身高取儿童血压参照行。
func (s *Standards) LookupBloodPressure(sex string, ageYears, heightCm int) (BPRow, bool) {
	for _, row := range s.bpRows[sex][ageYears] {
		if row.HeightMinCm != nil && heightCm < *row.HeightMinCm {
			continue
		}
		if row.HeightMaxCm != nil && heightCm > *row.HeightMaxCm {
			continue
		}
		return row, true
	}
	return BPRow{}, false
}
