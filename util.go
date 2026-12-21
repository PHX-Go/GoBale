package gobale

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

var digitReplacer = strings.NewReplacer(
	"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
	"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
)

// ToEnDigits converts Persian and Arabic digits to ASCII
func ToEnDigits(s string) string { return digitReplacer.Replace(s) }

var rxPhone = regexp.MustCompile(`^(?:0|98|\+98|0098)?(9\d{9})$`)

// NormalizePhone turns any Iranian mobile notation into the 989123456789 form Safir requires
func NormalizePhone(s string) (string, error) {
	s = ToEnDigits(strings.TrimSpace(s))
	s = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", "\u200c", "").Replace(s)
	m := rxPhone.FindStringSubmatch(s)
	if m == nil {
		return "", ErrInvalidPhone
	}
	return "98" + m[1], nil
}

// Money formats an integer with thousands separators
func Money(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// FormatBytes renders sizes such as 1.50 MB
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// OTP returns a cryptographically random numeric code of the given length
func OTP(length int) (string, error) {
	if length < 1 {
		length = 6
	}
	out := make([]byte, length)
	ten := big.NewInt(10)
	for i := range out {
		n, err := rand.Int(rand.Reader, ten)
		if err != nil {
			return "", err
		}
		out[i] = byte('0' + n.Int64())
	}
	return string(out), nil
}
