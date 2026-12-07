package moamalat

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// SecureHash signs message with HMAC-SHA256 under the hex-encoded key and
// returns the lowercase hex digest, as PHP's hash_hmac('sha256', $message,
// hex2bin($key)) does.
func SecureHash(hexKey, message string) (string, error) {
	key, err := decodeHex(hexKey)
	if err != nil {
		return "", err
	}

	return sign(key, message), nil
}

// CheckoutMessage is the string the Lightbox checkout signature covers.
func CheckoutMessage(amount, dateTimeLocalTrxn int64, merchantID, merchantReference, terminalID string) string {
	return "Amount=" + strconv.FormatInt(amount, 10) +
		"&DateTimeLocalTrxn=" + strconv.FormatInt(dateTimeLocalTrxn, 10) +
		"&MerchantId=" + merchantID +
		"&MerchantReference=" + merchantReference +
		"&TerminalId=" + terminalID
}

// RequestMessage is the string that signs the FilterTransactions and
// RefundTransaction API requests.
func RequestMessage(dateTimeLocalTrxn int64, merchantID, terminalID string) string {
	return "DateTimeLocalTrxn=" + strconv.FormatInt(dateTimeLocalTrxn, 10) +
		"&MerchantId=" + merchantID +
		"&TerminalId=" + terminalID
}

// NotificationMessage is the string a notification's SecureHash covers.
func NotificationMessage(amount, currency, dateTimeLocalTrxn, merchantID, terminalID string) string {
	return "Amount=" + amount +
		"&Currency=" + currency +
		"&DateTimeLocalTrxn=" + dateTimeLocalTrxn +
		"&MerchantId=" + merchantID +
		"&TerminalId=" + terminalID
}

// VerifyNotificationHash reports whether secureHash, in either case, is the
// HMAC-SHA256 of message under the hex-encoded notification key. The key is
// decoded as PHP's pack('H*', $key) does, so an odd-length key is padded with
// a zero nibble. A key with a character that is not hex never verifies.
func VerifyNotificationHash(hexKey, message, secureHash string) bool {
	key, err := decodePackedHex(hexKey)
	if err != nil {
		return false
	}
	expected := strings.ToUpper(sign(key, message))

	return hmac.Equal([]byte(expected), []byte(strings.ToUpper(secureHash)))
}

func sign(key []byte, message string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))

	return hex.EncodeToString(mac.Sum(nil))
}

func decodeHex(value string) ([]byte, error) {
	key, err := hex.DecodeString(value)
	if err != nil {
		return nil, ErrInvalidKey
	}

	return key, nil
}

func decodePackedHex(value string) ([]byte, error) {
	if len(value)%2 == 1 {
		value += "0"
	}

	return decodeHex(value)
}
