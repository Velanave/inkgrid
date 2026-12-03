package expr

import (
	"strings"

	"github.com/shopspring/decimal"
)

var (
	rmbDigits = []string{"零", "壹", "贰", "叁", "肆", "伍", "陆", "柒", "捌", "玖"}
	rmbSmall  = []string{"", "拾", "佰", "仟"}
	rmbBig    = []string{"", "万", "亿", "兆"}
)

// ToRMB converts a financial decimal amount into official Chinese uppercase currency (人民币大写)
// compliant with《支付结算办法》.
func ToRMB(d decimal.Decimal) string {
	rounded := d.Round(2)
	if rounded.IsZero() {
		return "零元整"
	}
	neg := rounded.IsNegative()
	if neg {
		rounded = rounded.Abs()
	}

	// String-based exact parsing avoids int64 overflow for arbitrarily large amounts
	fixed := rounded.StringFixed(2) // e.g. "1234.50"
	parts := strings.SplitN(fixed, ".", 2)
	intStr := parts[0]
	jiao := int(parts[1][0] - '0')
	fen := int(parts[1][1] - '0')

	var sb strings.Builder
	if neg {
		sb.WriteString("负")
	}

	if intStr != "0" {
		sb.WriteString(convertIntString(intStr))
		sb.WriteString("元")
	}

	if jiao == 0 && fen == 0 {
		sb.WriteString("整")
	} else {
		if jiao == 0 {
			if intStr != "0" {
				sb.WriteString("零")
			}
			sb.WriteString(rmbDigits[fen])
			sb.WriteString("分")
		} else if fen == 0 {
			sb.WriteString(rmbDigits[jiao])
			sb.WriteString("角整")
		} else {
			sb.WriteString(rmbDigits[jiao])
			sb.WriteString("角")
			sb.WriteString(rmbDigits[fen])
			sb.WriteString("分")
		}
	}
	return sb.String()
}

func convertIntString(s string) string {
	// Split right-to-left into 4-digit sections (个, 万, 亿, 兆)
	var sections []int
	for len(s) > 0 {
		start := len(s) - 4
		if start < 0 {
			start = 0
		}
		sec := 0
		for i := start; i < len(s); i++ {
			sec = sec*10 + int(s[i]-'0')
		}
		sections = append(sections, sec)
		s = s[:start]
	}

	var sb strings.Builder
	needZero := false
	for i := len(sections) - 1; i >= 0; i-- {
		sec := sections[i]
		if sec == 0 {
			needZero = true
			continue
		}
		if needZero || (i < len(sections)-1 && sec < 1000) {
			sb.WriteString("零")
		}
		sb.WriteString(convertSection(sec))
		if i < len(rmbBig) {
			sb.WriteString(rmbBig[i])
		}
		needZero = false
	}
	return sb.String()
}

func convertSection(sec int) string {
	var sb strings.Builder
	d3 := (sec / 1000) % 10
	d2 := (sec / 100) % 10
	d1 := (sec / 10) % 10
	d0 := sec % 10
	digits := [4]int{d3, d2, d1, d0}

	hasNonZero := false
	zeroPending := false
	for idx, dig := range digits {
		pos := 3 - idx
		if dig == 0 {
			if hasNonZero {
				zeroPending = true
			}
		} else {
			if zeroPending {
				sb.WriteString("零")
				zeroPending = false
			}
			sb.WriteString(rmbDigits[dig])
			sb.WriteString(rmbSmall[pos])
			hasNonZero = true
		}
	}
	return sb.String()
}
