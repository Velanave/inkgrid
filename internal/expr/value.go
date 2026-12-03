package expr

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type Kind uint8

const (
	KindNull Kind = iota
	KindBool
	KindDecimal
	KindString
	KindTime
	KindList
	KindMap
)

type Value struct {
	Kind Kind
	Bool bool
	Dec  decimal.Decimal
	Str  string
	Time time.Time
	List []Value
	Map  map[string]Value
}

func NullVal() Value                  { return Value{Kind: KindNull} }
func BoolVal(b bool) Value            { return Value{Kind: KindBool, Bool: b} }
func DecVal(d decimal.Decimal) Value  { return Value{Kind: KindDecimal, Dec: d} }
func IntVal(n int64) Value            { return Value{Kind: KindDecimal, Dec: decimal.NewFromInt(n)} }
func StrVal(s string) Value           { return Value{Kind: KindString, Str: s} }
func TimeVal(t time.Time) Value       { return Value{Kind: KindTime, Time: t} }
func ListVal(l []Value) Value         { return Value{Kind: KindList, List: l} }
func MapVal(m map[string]Value) Value { return Value{Kind: KindMap, Map: m} }

// FromAny converts raw Go/JSON values into exact typed Values (preserving json.Number as Decimal!).
func FromAny(v any) Value {
	if v == nil {
		return NullVal()
	}
	switch x := v.(type) {
	case Value:
		return x
	case bool:
		return BoolVal(x)
	case decimal.Decimal:
		return DecVal(x)
	case json.Number:
		if d, err := decimal.NewFromString(x.String()); err == nil {
			return DecVal(d)
		}
		return StrVal(x.String())
	case int:
		return IntVal(int64(x))
	case int32:
		return IntVal(int64(x))
	case int64:
		return IntVal(x)
	case uint:
		return IntVal(int64(x))
	case uint64:
		return DecVal(decimal.NewFromUint64(x))
	case float32:
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return NullVal()
		}
		return DecVal(decimal.NewFromFloat32(x))
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return NullVal()
		}
		return DecVal(decimal.NewFromFloat(x))
	case string:
		return StrVal(x)
	case []byte:
		return StrVal(string(x))
	case time.Time:
		return TimeVal(x)
	case []any:
		out := make([]Value, len(x))
		for i, item := range x {
			out[i] = FromAny(item)
		}
		return ListVal(out)
	case []map[string]any:
		out := make([]Value, len(x))
		for i, item := range x {
			out[i] = FromAny(item)
		}
		return ListVal(out)
	case map[string]any:
		m := make(map[string]Value, len(x))
		for k, item := range x {
			m[k] = FromAny(item)
		}
		return MapVal(m)
	case map[string]Value:
		return MapVal(x)
	default:
		return StrVal(fmt.Sprintf("%v", v))
	}
}

func (v Value) IsNull() bool { return v.Kind == KindNull }

func (v Value) AsDecimal() (decimal.Decimal, bool) {
	switch v.Kind {
	case KindDecimal:
		return v.Dec, true
	case KindString:
		s := strings.TrimSpace(strings.ReplaceAll(v.Str, ",", ""))
		if s == "" {
			return decimal.Zero, false
		}
		d, err := decimal.NewFromString(s)
		if err != nil {
			return decimal.Zero, false
		}
		return d, true
	case KindBool:
		if v.Bool {
			return decimal.NewFromInt(1), true
		}
		return decimal.Zero, true
	default:
		return decimal.Zero, false
	}
}

func (v Value) AsBool() bool {
	switch v.Kind {
	case KindNull:
		return false
	case KindBool:
		return v.Bool
	case KindDecimal:
		return !v.Dec.IsZero()
	case KindString:
		s := strings.ToLower(strings.TrimSpace(v.Str))
		return s != "" && s != "false" && s != "0"
	case KindList:
		return len(v.List) > 0
	case KindMap:
		return len(v.Map) > 0
	case KindTime:
		return !v.Time.IsZero()
	default:
		return false
	}
}

func (v Value) AsString() string {
	switch v.Kind {
	case KindNull:
		return ""
	case KindBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case KindDecimal:
		return v.Dec.String()
	case KindString:
		return v.Str
	case KindTime:
		return v.Time.Format("2006-01-02 15:04:05")
	case KindList:
		parts := make([]string, len(v.List))
		for i, item := range v.List {
			parts[i] = item.AsString()
		}
		return strings.Join(parts, ", ")
	default:
		return ""
	}
}

func (v Value) AsTime() (time.Time, bool) {
	if v.Kind == KindTime {
		return v.Time, true
	}
	if v.Kind == KindString {
		s := strings.TrimSpace(v.Str)
		layouts := []string{
			time.RFC3339,
			"2006-01-02 15:04:05",
			"2006-01-02",
			"2006/01/02 15:04:05",
			"2006/01/02",
		}
		for _, l := range layouts {
			if t, err := time.Parse(l, s); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// Compare compares two Values; returns -1, 0, +1.
func Compare(a, b Value) int {
	if a.Kind == KindNull && b.Kind == KindNull {
		return 0
	}
	if a.Kind == KindNull {
		return -1
	}
	if b.Kind == KindNull {
		return 1
	}
	if ad, okA := a.AsDecimal(); okA {
		if bd, okB := b.AsDecimal(); okB {
			return ad.Cmp(bd)
		}
	}
	as, bs := a.AsString(), b.AsString()
	if as < bs {
		return -1
	}
	if as > bs {
		return 1
	}
	return 0
}

// FormatValue applies Chinese accounting / percentage / date format patterns.
func FormatValue(v Value, pattern string) string {
	if v.IsNull() {
		return ""
	}
	if pattern == "" {
		return v.AsString()
	}
	if strings.ContainsAny(pattern, "YMDHms") && !strings.ContainsAny(pattern, "#0%") {
		if t, ok := v.AsTime(); ok {
			return FormatDate(t, pattern)
		}
	}
	if d, ok := v.AsDecimal(); ok {
		return FormatDecimal(d, pattern)
	}
	return v.AsString()
}

func FormatDecimal(d decimal.Decimal, pattern string) string {
	isPct := strings.HasSuffix(pattern, "%")
	p := strings.TrimSuffix(pattern, "%")
	prefix := ""
	if strings.HasPrefix(p, "¥") || strings.HasPrefix(p, "￥") || strings.HasPrefix(p, "$") {
		r := []rune(p)
		prefix = string(r[0])
		p = string(r[1:])
	}
	val := d
	if isPct {
		val = val.Mul(decimal.NewFromInt(100))
	}
	neg := val.IsNegative()
	if neg {
		val = val.Abs()
	}

	decimals := int32(0)
	if idx := strings.IndexByte(p, '.'); idx >= 0 {
		decimals = int32(len(p) - idx - 1)
	}
	rounded := val.Round(decimals)
	s := rounded.StringFixed(decimals)

	useComma := strings.Contains(p, ",")
	if useComma {
		parts := strings.SplitN(s, ".", 2)
		intPart := addThousandsSep(parts[0])
		if len(parts) == 2 {
			s = intPart + "." + parts[1]
		} else {
			s = intPart
		}
	}
	var out strings.Builder
	if neg {
		out.WriteByte('-')
	}
	out.WriteString(prefix)
	out.WriteString(s)
	if isPct {
		out.WriteByte('%')
	}
	return out.String()
}

func addThousandsSep(s string) string {
	n := len(s)
	if n <= 3 {
		return s
	}
	var sb strings.Builder
	rem := n % 3
	if rem > 0 {
		sb.WriteString(s[:rem])
		if n > rem {
			sb.WriteByte(',')
		}
	}
	for i := rem; i < n; i += 3 {
		sb.WriteString(s[i : i+3])
		if i+3 < n {
			sb.WriteByte(',')
		}
	}
	return sb.String()
}

func FormatDate(t time.Time, pattern string) string {
	replacer := strings.NewReplacer(
		"YYYY", "2006",
		"yyyy", "2006",
		"MM", "01",
		"DD", "02",
		"dd", "02",
		"HH", "15",
		"mm", "04",
		"ss", "05",
	)
	return t.Format(replacer.Replace(pattern))
}
