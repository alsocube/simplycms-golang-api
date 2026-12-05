package controllers

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

type User struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Access   string `json:"access"`
}

func parseUserID(c *gin.Context) (int64, bool) {
	userID, err := strconv.ParseInt(c.Param("user_id"), 10, 64)
	if err != nil || userID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return 0, false
	}
	return userID, true
}

func ListUsers(c *gin.Context) {

	rows, err := conn.Query(c.Request.Context(), "SELECT user_id, username, email, access FROM public.cms_users")
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch users"})
		return
	}
	defer rows.Close()

	users := make([]User, 0)
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.UserID, &u.Username, &u.Email, &u.Access); err != nil {
			log.Printf("Query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch users"})
			return
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch users"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"users": users, "count": len(users)})
}

func GetUserByID(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	row, err := conn.Query(c.Request.Context(), "SELECT user_id, username, email, access FROM public.cms_users WHERE user_id = $1", userID)
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch user"})
		return
	}
	defer row.Close()

	user := User{}
	if row.Next() {
		if err := row.Scan(&user.UserID, &user.Username, &user.Email, &user.Access); err != nil {
			log.Printf("Query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch user"})
			return
		}
	}
	if err := row.Err(); err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch user"})
		return
	}

	if user.UserID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"user": user})
}

func CreateUser(c *gin.Context) {
	var request struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	username := request.Username
	email := request.Email
	password := request.Password

	if username == "" || email == "" || password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Username, email, and password are required"})
		return
	}

	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid email format"})
		return
	}
	// if _, err := conn.Exec(c.Request.Context(), "CREATE UNIQUE INDEX IF NOT EXISTS cms_users_email_unique_idx ON public.cms_users (email)"); err != nil {
	// 	log.Printf("Failed to enforce email uniqueness: %v", err)
	// 	c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
	// 	return
	// }
	// if _, err := conn.Exec(c.Request.Context(), "CREATE UNIQUE INDEX IF NOT EXISTS cms_users_username_unique_idx ON public.cms_users (username)"); err != nil {
	// 	log.Printf("Failed to enforce username uniqueness: %v", err)
	// 	c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
	// 	return
	// }

	emailExists := false
	err = conn.QueryRow(c.Request.Context(), "SELECT EXISTS(SELECT 1 FROM public.cms_users WHERE email = $1)", email).Scan(&emailExists)
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	if emailExists {
		c.JSON(http.StatusConflict, gin.H{"error": "Email already exists"})
		return
	}

	usernameExists := false
	err = conn.QueryRow(c.Request.Context(), "SELECT EXISTS(SELECT 1 FROM public.cms_users WHERE username = $1)", username).Scan(&usernameExists)
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	if usernameExists {
		c.JSON(http.StatusConflict, gin.H{"error": "Username already exists"})
		return
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		log.Printf("Failed to generate salt: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	hashedPassword, err := pbkdf2.Key(sha256.New, password, salt, 100000, 32)
	if err != nil {
		log.Printf("Failed to hash password: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	access := "user"
	passwordHash := base64.StdEncoding.EncodeToString(append(salt, hashedPassword...))
	var userID int64
	err = conn.QueryRow(c.Request.Context(), "INSERT INTO public.cms_users (username, email, password, access) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING RETURNING user_id", username, email, passwordHash, access).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusConflict, gin.H{"error": "Username or email already exists"})
		return
	}
	if err != nil {
		log.Printf("Insert failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message":  "User created successfully",
		"user_id":  userID,
		"username": username,
		"email":    email,
		"access":   access,
	})
}

func UpdateUser(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}

	var request struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Access   string `json:"access"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	updates := make([]string, 0, 4)
	args := make([]any, 0, 5)
	addUpdate := func(column string, value any) {
		args = append(args, value)
		updates = append(updates, fmt.Sprintf("%s = $%d", column, len(args)))
	}

	if request.Username != "" {
		exist := false
		err := conn.QueryRow(c.Request.Context(), "SELECT EXISTS(SELECT 1 FROM public.cms_users WHERE username = $1 AND user_id != $2)", request.Username, userID).Scan(&exist)
		if err != nil {
			log.Printf("Query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user"})
			return
		}
		if exist {
			c.JSON(http.StatusConflict, gin.H{"error": "Username already exists"})
			return
		}
		addUpdate("username", request.Username)
	}
	if request.Email != "" {
		exists := false
		err := conn.QueryRow(c.Request.Context(), "SELECT EXISTS(SELECT 1 FROM public.cms_users WHERE email = $1 AND user_id != $2)", request.Email, userID).Scan(&exists)
		if err != nil {
			log.Printf("Query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user"})
			return
		}
		if exists {
			c.JSON(http.StatusConflict, gin.H{"error": "Email already exists"})
			return
		}
		address, err := mail.ParseAddress(request.Email)
		if err != nil || address.Address != request.Email {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid email format"})
			return
		}
		addUpdate("email", request.Email)
	}
	if request.Password != "" {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			log.Printf("Failed to generate salt: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user"})
			return
		}
		hashedPassword, err := pbkdf2.Key(sha256.New, request.Password, salt, 100000, 32)
		if err != nil {
			log.Printf("Failed to hash password: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user"})
			return
		}
		passwordHash := base64.StdEncoding.EncodeToString(append(salt, hashedPassword...))
		addUpdate("password", passwordHash)
	}
	if request.Access != "" {
		addUpdate("access", request.Access)
	}
	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "At least one field must be provided"})
		return
	}

	args = append(args, userID)
	query := "UPDATE public.cms_users SET " + strings.Join(updates, ", ") + fmt.Sprintf(" WHERE user_id = $%d", len(args))
	result, err := conn.Exec(c.Request.Context(), query, args...)
	if err != nil {
		log.Printf("Update failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update user"})
		return
	}
	if result.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "User updated successfully"})
}

func DeleteUser(c *gin.Context) {
	userID, ok := parseUserID(c)
	if !ok {
		return
	}
	result, err := conn.Exec(c.Request.Context(), "DELETE FROM public.cms_users WHERE user_id = $1", userID)
	if err != nil {
		log.Printf("Delete failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user"})
		return
	}
	if result.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "User deleted successfully"})
}
