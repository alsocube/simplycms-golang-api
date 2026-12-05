package main

import (
	"gin-quickstart/controllers"
	"log"
	"net/http"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/oaswrap/spec/adapter/ginopenapi"
	"github.com/oaswrap/spec/option"
)

// @title SimplyCMS API
// @version 2.0.0
// @description This is a simple CMS API built with Go and Gin framework.
// @termsOfService http://swagger.io/terms/

// @contact.name API Support
// @contact.url http://www.swagger.io/support
// @contact.email obongs221@gmail.com

// @license.name Apache 2.0
// @license.url http://www.apache.org/licenses/LICENSE-2.0.html

func main() {
	r := gin.Default()
	// conn db
	if message, err := controllers.Conn(); err != nil {
		log.Printf("\n\n%s: %v; \n\nshutting down...", message, err)
		return
	}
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

	api := ginopenapi.NewRouter(r,
		option.WithTitle("SimplyCMS"),
		option.WithVersion("2.0.0"),
		option.WithSwaggerUI(),
	)

	// health check
	api.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}).With(
		option.Summary("Health check endpoint"),
		option.Response(http.StatusOK, gin.H{"status": "ok"}),
		option.Tags("Health"),
	)

	// status responses
	type InternalErrorResponse struct {
		Error string `json:"error"`
	}
	type StatusNotFoundResponse struct {
		Error string `json:"error"`
	}
	type StatusBadRequestResponse struct {
		Error string `json:"error"`
	}
	type StatusConflictResponse struct {
		Error string `json:"error"`
	}

	// auth
	api.POST("/login", controllers.Login).With(
		option.Summary("Log in with an email or username and password"),
		option.Response(http.StatusOK, gin.H{"remember_token": "string"}),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusUnauthorized, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Auth"),
	)
	api.GET("/verify-token", controllers.AuthMiddleware(), controllers.VerifyToken).With(
		option.Summary("Validate a bearer token and return the user"),
		option.Response(http.StatusOK, new(controllers.User)),
		option.Response(http.StatusUnauthorized, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Auth"),
	)
	api.POST("/logout", controllers.AuthMiddleware(), controllers.Logout).With(
		option.Summary("Invalidate the current bearer token"),
		option.Response(http.StatusOK, gin.H{"message": "Logged out successfully"}),
		option.Response(http.StatusUnauthorized, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Auth"),
	)

	// users
	user := api.Group("/user")
	user.GET("/", controllers.ListUsers).With(
		option.Summary("Fetch all users"),
		option.Response(http.StatusOK, new(struct {
			Count int                `json:"count"`
			Users []controllers.User `json:"users"`
		})),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("User"),
	)
	user.GET("/:user_id", controllers.GetUserByID).With(
		option.Summary("Fetch a user by ID"),
		option.Response(http.StatusOK, new(struct {
			User controllers.User `json:"user"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusNotFound, new(StatusNotFoundResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("User"),
	)
	user.POST("/", controllers.CreateUser).With(
		option.Summary("Create a new user"),
		option.Response(http.StatusCreated, new(controllers.User)),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusConflict, new(StatusConflictResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("User"),
	)
	user.PUT("/:user_id", controllers.UpdateUser).With(
		option.Summary("Update a user by ID"),
		option.Response(http.StatusOK, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusNotFound, new(StatusNotFoundResponse)),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusConflict, new(StatusConflictResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("User"),
	)
	user.DELETE("/:user_id", controllers.DeleteUser).With(
		option.Summary("Delete a user by ID"),
		option.Response(http.StatusOK, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusNotFound, new(StatusNotFoundResponse)),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("User"),
	)

	// posts
	posts := api.Group("/posts")
	posts.GET("/", controllers.ListPosts).With(
		option.Summary("Fetch all posts"),
		option.Response(http.StatusOK, new(struct {
			Count int                `json:"count"`
			Posts []controllers.Post `json:"posts"`
		})),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.GET("/:post_id", controllers.GetPostByID).With(
		option.Summary("Fetch a post by ID"),
		option.Response(http.StatusOK, new(struct {
			Post controllers.Post `json:"post"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusNotFound, new(StatusNotFoundResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.POST("/", controllers.AuthMiddleware(), controllers.CreatePost).With(
		option.Summary("Create a new post"),
		option.Response(http.StatusCreated, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.PUT("/:post_id", controllers.AuthMiddleware(), controllers.UpdatePost).With(
		option.Summary("Update a post by ID"),
		option.Response(http.StatusOK, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.DELETE("/:post_id", controllers.AuthMiddleware(), controllers.DeletePost).With(
		option.Summary("Delete a post by ID"),
		option.Response(http.StatusOK, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)

	if err := r.Run(":8080"); err != nil {
		panic(err)
	}
}
