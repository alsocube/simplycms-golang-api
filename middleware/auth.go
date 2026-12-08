package middleware

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strings"

	"gin-quickstart/db"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

const (
	passwordSaltLength     = 16
	passwordHashLength     = 32
	passwordHashIterations = 100000
	authenticatedTokenKey  = "auth_token"
	// authenticatedUserIDContextKey must match the key controllers use when
	// reading the authenticated user's id off the request context.
	authenticatedUserIDContextKey = "user_id"
	adminAccessLevel              = "admin"
)

type authUser struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Access   string `json:"access"`
}

func generateAuthToken() (string, error) {
	randomBytes := make([]byte, 32)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(randomBytes), nil
}

func verifyPassword(storedPassword, password string) bool {
	decoded, err := base64.StdEncoding.DecodeString(storedPassword)
	if err != nil || len(decoded) != passwordSaltLength+passwordHashLength {
		return false
	}

	salt := decoded[:passwordSaltLength]
	storedHash := decoded[passwordSaltLength:]
	computedHash, err := pbkdf2.Key(sha256.New, password, salt, passwordHashIterations, passwordHashLength)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(storedHash, computedHash) == 1
}

func bearerToken(c *gin.Context) string {
	header := c.GetHeader("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
}

func Login(c *gin.Context) {
	var request struct {
		Email    string `json:"email"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	request.Email = strings.TrimSpace(request.Email)
	request.Username = strings.TrimSpace(request.Username)
	if request.Password == "" || (request.Email == "" && request.Username == "") || (request.Email != "" && request.Username != "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Provide either an email or username and a password"})
		return
	}

	var user authUser
	var storedPassword string
	var err error
	if request.Email != "" {
		err = db.DB.QueryRow(c.Request.Context(), "SELECT user_id, username, email, access, password FROM public.cms_users WHERE email = $1", request.Email).
			Scan(&user.UserID, &user.Username, &user.Email, &user.Access, &storedPassword)
	} else {
		err = db.DB.QueryRow(c.Request.Context(), "SELECT user_id, username, email, access, password FROM public.cms_users WHERE username = $1", request.Username).
			Scan(&user.UserID, &user.Username, &user.Email, &user.Access, &storedPassword)
	}
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !verifyPassword(storedPassword, request.Password)) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials"})
		return
	}
	if err != nil {
		log.Printf("Login query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log in"})
		return
	}

	token, err := generateAuthToken()
	if err != nil {
		log.Printf("Token generation failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log in"})
		return
	}
	if _, err := db.DB.Exec(c.Request.Context(), "UPDATE public.cms_users SET remember_token = $1 WHERE user_id = $2", token, user.UserID); err != nil {
		log.Printf("Token persistence failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log in"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"remember_token": token,
		"user_id":        user.UserID,
		"username":       user.Username,
		"email":          user.Email,
		"access":         user.Access,
	})
}

func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c)
		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Missing or invalid authorization token"})
			c.Abort()
			return
		}

		var userID int64
		err := db.DB.QueryRow(c.Request.Context(), "SELECT user_id FROM public.cms_users WHERE remember_token = $1", token).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
			c.Abort()
			return
		}
		if err != nil {
			log.Printf("Token lookup failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to authenticate request"})
			c.Abort()
			return
		}

		c.Set(authenticatedUserIDContextKey, userID)
		c.Set(authenticatedTokenKey, token)
		c.Next()
	}
}

// hasAdminAccess reports whether the stored access level grants admin rights.
func hasAdminAccess(access string) bool {
	return strings.EqualFold(strings.TrimSpace(access), adminAccessLevel)
}

// AdminMiddleware must be chained after AuthMiddleware and rejects any user
// whose access level is not "admin".
func AdminMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		userIDValue, exists := c.Get(authenticatedUserIDContextKey)
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
			c.Abort()
			return
		}
		userID, ok := userIDValue.(int64)
		if !ok || userID <= 0 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
			c.Abort()
			return
		}

		var access string
		err := db.DB.QueryRow(c.Request.Context(), "SELECT COALESCE(access, '') FROM public.cms_users WHERE user_id = $1", userID).Scan(&access)
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
			c.Abort()
			return
		}
		if err != nil {
			log.Printf("Access lookup failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to authenticate request"})
			c.Abort()
			return
		}

		if !hasAdminAccess(access) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Admin access required"})
			c.Abort()
			return
		}

		c.Next()
	}
}

func VerifyToken(c *gin.Context) {
	userIDValue, exists := c.Get(authenticatedUserIDContextKey)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
		return
	}
	userID, ok := userIDValue.(int64)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
		return
	}

	var user authUser
	err := db.DB.QueryRow(c.Request.Context(), "SELECT user_id, username, email, access FROM public.cms_users WHERE user_id = $1", userID).
		Scan(&user.UserID, &user.Username, &user.Email, &user.Access)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
		return
	}
	if err != nil {
		log.Printf("User lookup for token failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify token"})
		return
	}
	c.JSON(http.StatusOK, user)
}

func Logout(c *gin.Context) {
	tokenValue, exists := c.Get(authenticatedTokenKey)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
		return
	}
	token, ok := tokenValue.(string)
	if !ok || token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid token"})
		return
	}

	if _, err := db.DB.Exec(c.Request.Context(), "UPDATE public.cms_users SET remember_token = NULL WHERE remember_token = $1", token); err != nil {
		log.Printf("Logout failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log out"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Logged out successfully"})
}
