package middleware

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestVerifyPasswordMatchesCreateUserHashFormat(t *testing.T) {
	salt := []byte("0123456789abcdef")
	password := "test-password"
	hash, err := pbkdf2.Key(sha256.New, password, salt, passwordHashIterations, passwordHashLength)
	if err != nil {
		t.Fatalf("pbkdf2.Key() error = %v", err)
	}
	stored := base64.StdEncoding.EncodeToString(append(salt, hash...))

	if !verifyPassword(stored, password) {
		t.Fatal("verifyPassword() rejected the correct password")
	}
	if verifyPassword(stored, "incorrect-password") {
		t.Fatal("verifyPassword() accepted an incorrect password")
	}
	if verifyPassword("not-base64", password) {
		t.Fatal("verifyPassword() accepted an invalid stored hash")
	}
}

func TestGenerateAuthTokenIs32ByteHex(t *testing.T) {
	token, err := generateAuthToken()
	if err != nil {
		t.Fatalf("generateAuthToken() error = %v", err)
	}
	decoded, err := hex.DecodeString(token)
	if err != nil {
		t.Fatalf("generated token is not hex: %v", err)
	}
	if len(decoded) != 32 {
		t.Fatalf("decoded token length = %d, want 32", len(decoded))
	}
}

func TestAuthMiddlewareRejectsMissingToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/private", AuthMiddleware(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/private", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestHasAdminAccess(t *testing.T) {
	for access, want := range map[string]bool{
		"admin":   true,
		"ADMIN":   true,
		" admin ": true,
		"user":    false,
		"":        false,
	} {
		if got := hasAdminAccess(access); got != want {
			t.Errorf("hasAdminAccess(%q) = %v, want %v", access, got, want)
		}
	}
}

func TestAdminMiddlewareRejectsMissingUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/admin", AdminMiddleware(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/admin", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestLoginRejectsInvalidRequestBeforeDatabaseAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/login", Login)

	for _, body := range []string{
		`{}`,
		`{"email":"alice@example.com","username":"alice","password":"secret"}`,
		`{"username":"alice"}`,
	} {
		t.Run(body, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body = %s", response.Code, http.StatusBadRequest, response.Body.String())
			}
		})
	}
}
