package auth

import (
	"testing"
	"time"
	"github.com/google/uuid"
	"net/http"
)

func TestMakeAndValidateJWT(t *testing.T) {
	tokenSecret := "some-secret-key"
	userID := uuid.New()

	t.Run("valid token", func(t *testing.T) {
		token, err := MakeJWT(userID, tokenSecret, time.Hour)
		if err != nil {
			t.Fatalf("expected no error creating JWT, got %v", err)
		}

		parsedID, err := ValidateJWT(token, tokenSecret)
		if err != nil {
			t.Fatalf("expected no error validating JWT, got %v", err)
		}
		if parsedID != userID {
			t.Errorf("expected user ID %v, got %v", userID, parsedID)
		}
	})

	t.Run("expired token is rejected", func(t *testing.T) {
		token, err := MakeJWT(userID, tokenSecret, -time.Minute)
		if err != nil {
			t.Fatalf("expected no error creating expired JWT, got %v", err)
		}

		_, err = ValidateJWT(token, tokenSecret)
		if err == nil {
			t.Fatal("expected error for expired token, got nil")
		}
	})

	t.Run("wrong token is rejected", func(t *testing.T) {
		token, err := MakeJWT(userID, tokenSecret, time.Hour)
		if err != nil {
			t.Fatalf("expected no error creating JWT, got %v", err)
		}

		_, err = ValidateJWT(token, "wrong-secret-key")
		if err == nil {
			t.Fatal("expected error when validating with wrong secret, got nil")
		}
	})
}

func TestGetBearerToken(t *testing.T) {
	t.Run("valid bearer token", func(t *testing.T) {
		headers := http.Header{}
		headers.Set("Authorization", "Bearer my-secret-token")

		token, err := GetBearerToken(headers)
		if err != nil {
			t.Fatalf("expeted no error, got %v", err)
		}
		if token != "my-secret-token" {
			t.Errorf("expected 'my-secret-token', got %v", err)
		}
	})

	t.Run("missing header", func(t *testing.T) {
		headers := http.Header{}

		_, err := GetBearerToken(headers)
		if err == nil {
			t.Fatal("expected error for missing header, got nil")
		}
	})

	t.Run("malformed header", func(t *testing.T) {
		headers := http.Header{}
		headers.Set("Authorization", "InvalidPrefix my-secret-token")

		_, err := GetBearerToken(headers)
		if err == nil {
			t.Fatal("expected error for malformed header, got nil")
		}
	})
}
