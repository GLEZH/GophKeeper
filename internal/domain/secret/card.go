package secret

import (
	"strings"
	"time"
)

const (
	minCardNumberLength = 12
	maxCardNumberLength = 19
	cardExpiryLayout    = "01/06"
)

// CardNumber is a bank card number that passed the Luhn check
type CardNumber string

// ParseCardNumber removes separators and validates a bank card number
func ParseCardNumber(value string) (CardNumber, error) {
	value = strings.NewReplacer(" ", "", "-", "").Replace(value)
	if len(value) < minCardNumberLength || len(value) > maxCardNumberLength {
		return "", ErrInvalidCardNumber
	}

	sum := 0
	double := false
	for i := len(value) - 1; i >= 0; i-- {
		if value[i] < '0' || value[i] > '9' {
			return "", ErrInvalidCardNumber
		}
		digit := int(value[i] - '0')
		if double {
			digit *= 2
			if digit > 9 {
				digit -= 9
			}
		}
		sum += digit
		double = !double
	}
	if sum%10 != 0 {
		return "", ErrInvalidCardNumber
	}

	return CardNumber(value), nil
}

// String returns the card number without separators
func (n CardNumber) String() string {
	return string(n)
}

// Card is bank card data
//
// Expiry has the MM/YY form, Expiry and CVV may be empty
type Card struct {
	Number CardNumber
	Holder string
	Expiry string
	CVV    string
}

// Validate checks the card number, the expiry date and the security code
func (c Card) Validate() error {
	if _, err := ParseCardNumber(c.Number.String()); err != nil {
		return err
	}
	if c.Expiry != "" {
		if _, err := time.Parse(cardExpiryLayout, c.Expiry); err != nil {
			return ErrInvalidCardExpiry
		}
	}
	if c.CVV != "" && !validCardCode(c.CVV) {
		return ErrInvalidCardCode
	}
	return nil
}

func validCardCode(value string) bool {
	if len(value) != 3 && len(value) != 4 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}
