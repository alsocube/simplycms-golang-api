package main

import (
	"gin-quickstart/controllers"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func main() {
	r := gin.Default()
	// conn db
	controllers.Conn()
	// cors
	r.Use(cors.New(
		cors.Config{
			AllowOrigins:     []string{"http://localhost:5173", "https://www.simplycms.my.id", "https://simplycms.my.id"},
			AllowMethods:     []string{"GET", "POST", "PUT", "DELETE"},
			AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
			ExposeHeaders:    []string{"Content-Length"},
			AllowCredentials: true,
			MaxAge:           12 * time.Hour,
		},
	))

	// users
	r.GET("/user", controllers.ListUsers)

	// posts
	r.GET("/posts", controllers.ListPosts)

	r.Run(":8080")
}
