package services

import (
	"strings"
	"testing"
)

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "lowercase and trim",
			input: "  USER@Example.COM  ",
			want:  "user@example.com",
		},
		{
			name:  "already normalized",
			input: "user@example.com",
			want:  "user@example.com",
		},
		{
			name:  "invalid UTF-8 preserved",
			input: "user\xff@example.com",
			want:  "user\xff@example.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeEmail(tt.input)

			if got != tt.want {
				t.Errorf(
					"normalizeEmail() = %q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}

func TestValidateEmail(t *testing.T) {
	tests := []struct {
		name  string
		email string
		valid bool
	}{
		{"valid", "user@example.com", true},
		{"empty", "", false},
		{"missing domain", "user@", false},
		{"missing at", "example.com", false},
		{
			"display name",
			"User <user@example.com>",
			false,
		},
		{
			"invalid UTF-8",
			"user\xff@example.com",
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validation := NewValidationError()

			validateEmail(
				validation,
				tt.email,
			)

			got := !validation.HasErrors()

			if got != tt.valid {
				t.Errorf(
					"valid = %v, want %v",
					got,
					tt.valid,
				)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		valid    bool
	}{
		{"empty", "", false},
		{"too short", "1234567", false},
		{"minimum length", "12345678", true},
		{"ASCII maximum", strings.Repeat("a", 72), true},
		{"ASCII too long", strings.Repeat("a", 73), false},
		{"Unicode valid", "пароль123", true},
		{"Unicode maximum", strings.Repeat("я", 36), true},
		{"Unicode too long", strings.Repeat("я", 37), false},
		{"invalid UTF-8", "password\xff", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validation := NewValidationError()

			validatePassword(
				validation,
				tt.password,
			)

			got := !validation.HasErrors()

			if got != tt.valid {
				t.Errorf(
					"valid = %v, want %v",
					got,
					tt.valid,
				)
			}
		})
	}
}

func TestValidateText(t *testing.T) {
	tests := []struct {
		name  string
		value string
		valid bool
	}{
		{"valid", "Антон", true},
		{"empty", "", false},
		{"too short", "А", false},
		{"too long", strings.Repeat("А", 151), false},
		{"control character", "Антон\n", false},
		{"invalid UTF-8", "Антон\xff", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validation := NewValidationError()

			validateText(
				validation,
				"full_name",
				"ФИО",
				tt.value,
				2,
				150,
			)

			got := !validation.HasErrors()

			if got != tt.valid {
				t.Errorf(
					"valid = %v, want %v",
					got,
					tt.valid,
				)
			}
		})
	}
}

func TestSessionToken(t *testing.T) {
	token, err := generateToken()

	if err != nil {
		t.Fatal(err)
	}

	if len(token) != 64 {
		t.Errorf(
			"token length = %d, want 64",
			len(token),
		)
	}

	if !validToken(token) {
		t.Error("generated token is invalid")
	}

	hash := hashToken(token)

	if len(hash) != 64 {
		t.Errorf(
			"hash length = %d, want 64",
			len(hash),
		)
	}

	if token == hash {
		t.Error("token and hash must differ")
	}

	if hashToken(token) != hash {
		t.Error("token hash must be deterministic")
	}

	if validToken("invalid") {
		t.Error("invalid token accepted")
	}

	if validToken(strings.Repeat("z", 64)) {
		t.Error("non-hexadecimal token accepted")
	}
}

func TestValidationError(t *testing.T) {
	validation := NewValidationError()

	if validation.Result() != nil {
		t.Error("empty validation must return nil")
	}

	validation.Add("email", "invalid email")

	if !validation.HasErrors() {
		t.Error("validation must contain errors")
	}

	if validation.Result() == nil {
		t.Error("validation must return an error")
	}

	if validation.Fields["email"] != "invalid email" {
		t.Error("field error was not saved")
	}
}
