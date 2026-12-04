package controllers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGetUserByIDRejectsInvalidIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.GET("/users/:user_id", GetUserByID)

	tests := []struct {
		name string
		id   string
	}{
		{name: "not a number", id: "abc"},
		{name: "zero", id: "0"},
		{name: "negative", id: "-1"},
		{name: "overflows int64", id: "9223372036854775808"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/users/"+tt.id, nil)
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
			}
			if got, want := strings.TrimSpace(response.Body.String()), `{"error":"Invalid user ID"}`; got != want {
				t.Errorf("response body = %q, want %q", got, want)
			}
		})
	}
}

func TestCreateUserRejectsInvalidInput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name         string
		body         string
		wantResponse string
	}{
		{
			name:         "missing required fields",
			body:         `{"username":"alice"}`,
			wantResponse: `{"error":"Username, email, and password are required"}`,
		},
		{
			name:         "invalid email",
			body:         `{"username":"alice","email":"not-an-email","password":"secret"}`,
			wantResponse: `{"error":"Invalid email format"}`,
		},
		{
			name:         "malformed JSON",
			body:         `{"username":`,
			wantResponse: `{"error":"Invalid request body"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/users", CreateUser)

			request := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(tt.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
			}
			if got := strings.TrimSpace(response.Body.String()); got != tt.wantResponse {
				t.Errorf("response body = %q, want %q", got, tt.wantResponse)
			}
		})
	}
}
