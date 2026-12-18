package health

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Scale 是健康指标值的定点放大倍率。
const Scale int64 = 1_000_000

// ErrInvalidDecimal 表示数值不是允许的十进制格式或小数位超限。
var ErrInvalidDecimal = errors.New("invalid decimal")

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ParseDecimal 把十进制字符串按允许的小数位解析为 1e6 定点整数。
func ParseDecimal(raw string, decimals int) (int64, error) {
	if decimals < 0 || decimals > 6 {
		return 0, ErrInvalidDecimal
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, ErrInvalidDecimal
	}
	intPart, fracPart, hasDot := strings.Cut(s, ".")
	if !allDigits(intPart) {
		return 0, ErrInvalidDecimal
	}
	if hasDot {
		if !allDigits(fracPart) || len(fracPart) > decimals {
			return 0, ErrInvalidDecimal
		}
	}
	whole, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, ErrInvalidDecimal
	}
	frac := fracPart + strings.Repeat("0", 6-len(fracPart))
	fracValue, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, ErrInvalidDecimal
	}
	if whole > (math.MaxInt64-fracValue)/Scale {
		return 0, ErrInvalidDecimal
	}
	return whole*Scale + fracValue, nil
}

// RoundHalfUpTo 把 1e6 定点值四舍五入到指定小数位，仍以 1e6 定点返回。
func RoundHalfUpTo(scaled int64, decimals int) int64 {
	if decimals >= 6 {
		return scaled
	}
	if decimals < 0 {
		decimals = 0
	}
	factor := int64(1)
	for i := decimals; i < 6; i++ {
		factor *= 10
	}
	if scaled < 0 {
		return -((-scaled + factor/2) / factor) * factor
	}
	return (scaled + factor/2) / factor * factor
}

// FormatDecimal 把 1e6 定点值按指定小数位格式化，多余位四舍五入。
func FormatDecimal(scaled int64, decimals int) string {
	if decimals < 0 {
		decimals = 0
	}
	if decimals > 6 {
		decimals = 6
	}
	rounded := RoundHalfUpTo(scaled, decimals)
	sign := ""
	if rounded < 0 {
		sign = "-"
		rounded = -rounded
	}
	factor := int64(1)
	for i := decimals; i < 6; i++ {
		factor *= 10
	}
	whole := rounded / Scale
	if decimals == 0 {
		return sign + strconv.FormatInt(whole, 10)
	}
	return fmt.Sprintf("%s%d.%0*d", sign, whole, decimals, rounded%Scale/factor)
}

// DecimalDigits 返回合法十进制字符串的小数位数量。
func DecimalDigits(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	intPart, fracPart, hasDot := strings.Cut(s, ".")
	if !allDigits(intPart) {
		return 0, false
	}
	if !hasDot {
		return 0, true
	}
	if !allDigits(fracPart) {
		return 0, false
	}
	return len(fracPart), true
}
