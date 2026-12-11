package main

import (
	"gin-quickstart/controllers"
	"gin-quickstart/db"
	"gin-quickstart/middleware"
	"gin-quickstart/models"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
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
	if message, err := db.Conn(); err != nil {
		log.Printf("\n\n%s: %v; \n\nshutting down...", message, err)
		return
	}
	// cors
	r.Use(cors.New(
		cors.Config{
			AllowOriginFunc: func(origin string) bool {
				switch origin {
				case "http://localhost:5173",
					"http://localhost:3000",
					"https://www.simplycms.my.id",
					"https://simplycms.my.id":
					return true
				}
				// Vercel production + preview deployments
				if u, err := url.Parse(origin); err == nil &&
					(u.Scheme == "https" || u.Scheme == "http") &&
					(strings.HasSuffix(u.Hostname(), ".vercel.app") || u.Hostname() == "vercel.app") {
					return true
				}
				return false
			},
			AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Requested-With"},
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
	api.POST("/login", middleware.Login).With(
		option.Summary("Log in with an email or username and password"),
		option.Response(http.StatusOK, gin.H{"remember_token": "string"}),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusUnauthorized, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Auth"),
	)
	api.GET("/verify-token", middleware.AuthMiddleware(), middleware.VerifyToken).With(
		option.Summary("Validate a bearer token and return the user"),
		option.Response(http.StatusOK, new(models.User)),
		option.Response(http.StatusUnauthorized, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Auth"),
	)
	api.POST("/logout", middleware.AuthMiddleware(), middleware.Logout).With(
		option.Summary("Invalidate the current bearer token"),
		option.Response(http.StatusOK, gin.H{"message": "Logged out successfully"}),
		option.Response(http.StatusUnauthorized, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Auth"),
	)

	// users
	user := api.Group("/user")
	user.GET("", controllers.ListUsers).With(
		option.Summary("Fetch all users"),
		option.Response(http.StatusOK, new(struct {
			Count int           `json:"count"`
			Users []models.User `json:"users"`
		})),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("User"),
	)
	user.GET("/:user_id", controllers.GetUserByID).With(
		option.Summary("Fetch a user by ID"),
		option.Response(http.StatusOK, new(struct {
			User models.User `json:"user"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusNotFound, new(StatusNotFoundResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("User"),
	)
	user.POST("", controllers.CreateUser).With(
		option.Summary("Create a new user"),
		option.Response(http.StatusCreated, new(models.User)),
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
	posts.GET("", controllers.ListPosts).With(
		option.Summary("Fetch all posts"),
		option.Response(http.StatusOK, new(struct {
			Count int           `json:"count"`
			Posts []models.Post `json:"posts"`
		})),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.GET("/:post_id", controllers.GetPostByID).With(
		option.Summary("Fetch a post by ID"),
		option.Response(http.StatusOK, new(struct {
			Post models.Post `json:"post"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusNotFound, new(StatusNotFoundResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.POST("", middleware.AuthMiddleware(), controllers.CreatePost).With(
		option.Summary("Create a new post"),
		option.Response(http.StatusCreated, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.PUT("/:post_id", middleware.AuthMiddleware(), controllers.UpdatePost).With(
		option.Summary("Update a post by ID"),
		option.Response(http.StatusOK, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)
	posts.DELETE("/:post_id", middleware.AuthMiddleware(), controllers.DeletePost).With(
		option.Summary("Delete a post by ID"),
		option.Response(http.StatusOK, new(struct {
			Message string `json:"message"`
		})),
		option.Response(http.StatusBadRequest, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("Post"),
	)

	// r2
	r2 := api.Group("/r2", middleware.AuthMiddleware(), middleware.AdminMiddleware())
	r2.GET("/metrics", controllers.R2Metrics).With(
		option.Summary("Compute R2 bucket usage metrics"),
		option.Response(http.StatusOK, new(struct {
			Success bool                        `json:"success"`
			Result  controllers.R2MetricsResult `json:"result"`
		})),
		option.Response(http.StatusUnauthorized, new(StatusBadRequestResponse)),
		option.Response(http.StatusForbidden, new(StatusBadRequestResponse)),
		option.Response(http.StatusInternalServerError, new(InternalErrorResponse)),
		option.Tags("R2"),
	)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	if err := r.Run(":" + port); err != nil {
		panic(err)
	}
}
