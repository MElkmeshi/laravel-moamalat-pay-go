package moamalat

import (
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Values is a JSON object the gateway sent, with numbers kept as json.Number.
type Values map[string]any

// Get returns the value under key and whether the key was present.
func (v Values) Get(key string) (any, bool) {
	value, ok := v[key]

	return value, ok
}

// GetOr returns the value under key, or fallback when the key is missing.
func (v Values) GetOr(key string, fallback any) any {
	if value, ok := v[key]; ok {
		return value
	}

	return fallback
}

// String returns the value under key as PHP would print it: numbers in their
// PHP form, true as "1", and false, null or a missing key as "".
func (v Values) String(key string) string {
	return phpString(v[key])
}

func phpString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "1"
		}

		return ""
	case json.Number:
		return phpNumber(typed)
	case float64:
		return phpFloat(typed)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case map[string]any, []any:
		return "Array"
	default:
		encoded, _ := json.Marshal(typed)

		return strings.Trim(string(encoded), "\"")
	}
}

func phpNumber(number json.Number) string {
	text := number.String()
	if !strings.ContainsAny(text, ".eE") {
		if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
			return strconv.FormatInt(integer, 10)
		}
	}
	float, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return text
	}

	return phpFloat(float)
}

func phpFloat(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NAN"
	case math.IsInf(value, 1):
		return "INF"
	case math.IsInf(value, -1):
		return "-INF"
	case value == 0:
		if math.Signbit(value) {
			return "-0"
		}

		return "0"
	}
	sign := ""
	if value < 0 {
		sign, value = "-", -value
	}
	mantissa, exponentText, _ := strings.Cut(strconv.FormatFloat(value, 'e', 13, 64), "e")
	exponent, _ := strconv.Atoi(exponentText)
	digits := strings.TrimRight(strings.Replace(mantissa, ".", "", 1), "0")
	switch {
	case exponent < -4 || exponent >= 14:
		scientific := digits[:1] + ".0"
		if len(digits) > 1 {
			scientific = digits[:1] + "." + digits[1:]
		}
		exponentSign := "+"
		if exponent < 0 {
			exponentSign, exponent = "-", -exponent
		}

		return sign + scientific + "E" + exponentSign + strconv.Itoa(exponent)
	case exponent < 0:
		return sign + "0." + strings.Repeat("0", -exponent-1) + digits
	case len(digits) <= exponent+1:
		return sign + digits + strings.Repeat("0", exponent+1-len(digits))
	default:
		return sign + digits[:exponent+1] + "." + digits[exponent+1:]
	}
}

func phpTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != "" && typed != "0"
	case json.Number:
		float, err := typed.Float64()

		return err != nil || float != 0
	case float64:
		return typed != 0
	case map[string]any:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	default:
		return true
	}
}

func phpEqualsInt(value any, want int64) bool {
	var text string
	switch typed := value.(type) {
	case json.Number:
		text = typed.String()
	case string:
		text = strings.TrimSpace(typed)
	case float64:
		return typed == float64(want)
	case bool:
		return typed == (want != 0)
	case nil:
		return want == 0
	default:
		return false
	}
	number, ok := new(big.Rat).SetString(text)
	if !ok {
		return false
	}

	return number.Cmp(new(big.Rat).SetInt64(want)) == 0
}
