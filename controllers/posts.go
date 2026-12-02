package controllers

import (
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

func ListPosts(c *gin.Context) {
	type post struct {
		PostID      int64     `json:"post_id"`
		UserID      int64     `json:"user_id"`
		DisplayName string    `json:"display_name"`
		Title       string    `json:"title"`
		Contents    string    `json:"contents"`
		CreatedAt   time.Time `json:"created_at"`
		FilePath    string    `json:"file_path"`
		UpdatedAt   time.Time `json:"updated_at"`
		FileName    string    `json:"file_name"`
	}

	rows, err := conn.Query(c.Request.Context(), "SELECT post_id, user_id, display_name, title, COALESCE(contents, 'null'), created_at, file_path, updated_at, file_name FROM public.cms_posts order by created_at desc")
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch posts"})
		return
	}
	defer rows.Close()

	posts := make([]post, 0)
	for rows.Next() {
		var u post
		if err := rows.Scan(&u.PostID, &u.UserID, &u.DisplayName, &u.Title, &u.Contents, &u.CreatedAt, &u.FilePath, &u.UpdatedAt, &u.FileName); err != nil {
			log.Printf("Query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch posts"})
			return
		}
		posts = append(posts, u)
	}
	if err := rows.Err(); err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch posts"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"posts": posts,
	})
}
