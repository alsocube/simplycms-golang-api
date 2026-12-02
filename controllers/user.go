package controllers

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

func ListUsers(c *gin.Context) {

	type user struct {
		UserID   int64  `json:"user_id"`
		Username string `json:"username"`
		Email    string `json:"email"`
		Access   string `json:"access"`
	}

	rows, err := conn.Query(c.Request.Context(), "SELECT user_id, username, email, access FROM public.cms_users")
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch users"})
		return
	}
	defer rows.Close()

	users := make([]user, 0)
	for rows.Next() {
		var u user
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

	c.JSON(http.StatusOK, gin.H{
		"users": users,
	})
}
