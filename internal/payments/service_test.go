package payments

import (
	"testing"
)

func TestIsDefinitivePaystackError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "nil error is not definitive",
			err:  nil,
			want: false,
		},
		{
			name: "400 bad request is definitive",
			err:  &paystackError{status: 400, msg: "invalid request"},
			want: true,
		},
		{
			name: "401 unauthorized is definitive",
			err:  &paystackError{status: 401, msg: "invalid key"},
			want: true,
		},
		{
			name: "403 forbidden is definitive",
			err:  &paystackError{status: 403, msg: "forbidden"},
			want: true,
		},
		{
			name: "404 not found is definitive",
			err:  &paystackError{status: 404, msg: "not found"},
			want: true,
		},
		{
			name: "429 rate limit is ambiguous",
			err:  &paystackError{status: 429, msg: "too many requests"},
			want: false,
		},
		{
			name: "500 internal error is ambiguous",
			err:  &paystackError{status: 500, msg: "server error"},
			want: false,
		},
		{
			name: "502 bad gateway is ambiguous",
			err:  &paystackError{status: 502, msg: "bad gateway"},
			want: false,
		},
		{
			name: "network error is ambiguous",
			err:  &paystackError{status: 0, msg: "connection refused"},
			want: false,
		},
		{
			name: "decode error is ambiguous",
			err:  &paystackError{status: 0, msg: "decode paystack response: invalid character"},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isDefinitivePaystackError(tt.err); got != tt.want {
				t.Errorf("isDefinitivePaystackError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// paystackError mimics the error strings produced by the Paystack client.
type paystackError struct {
	status int
	msg    string
}

func (e *paystackError) Error() string {
	if e.status == 0 {
		return e.msg
	}
	return "paystack status " + itoa(e.status) + ": " + e.msg
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append(digits, byte('0'+n%10))
		n /= 10
	}
	// Reverse digits.
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return string(digits)
}
