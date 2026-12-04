package controllers

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

const (
	GuestUserID      int64 = 1999
	PostCDNBaseURL         = "https://cdn.simplycms.my.id"
	maxPostImageSize int64 = 10 << 20
)

const postFilenameLength = 40

const authenticatedUserIDContextKey = "user_id"

type Post struct {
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

func parsePostID(c *gin.Context) (int64, bool) {
	postID, err := strconv.ParseInt(c.Param("post_id"), 10, 64)
	if err != nil || postID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid post ID"})
		return 0, false
	}
	return postID, true
}

var (
	errPostImageTooLarge     = errors.New("post image exceeds the size limit")
	errUnsupportedImage      = errors.New("unsupported image format")
	errInvalidPostImageEntry = errors.New("post image metadata does not match the configured R2 path")
)

func postUserID(c *gin.Context) int64 {
	value, ok := c.Get(authenticatedUserIDContextKey)
	if !ok {
		return GuestUserID
	}

	var userID int64
	switch id := value.(type) {
	case int:
		userID = int64(id)
	case int32:
		userID = int64(id)
	case int64:
		userID = id
	}
	if userID <= 0 {
		return GuestUserID
	}
	return userID
}

func postImageExtension(header []byte) (string, bool) {
	contentType := http.DetectContentType(header)
	switch contentType {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/gif":
		return ".gif", true
	}

	if len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WEBP" {
		return ".webp", true
	}
	if len(header) >= 12 && string(header[4:8]) == "ftyp" && (strings.Contains(string(header[8:]), "avif") || strings.Contains(string(header[8:]), "avis")) {
		return ".avif", true
	}
	return "", false
}

func randomPostFilename(extension string) (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	filename := make([]byte, postFilenameLength)
	randomBytes := make([]byte, 64)
	for written := 0; written < len(filename); {
		if _, err := rand.Read(randomBytes); err != nil {
			return "", err
		}
		for _, value := range randomBytes {
			// 248 is the largest multiple of 62 below 256, avoiding modulo bias.
			if value >= 248 {
				continue
			}
			filename[written] = alphabet[int(value)%len(alphabet)]
			written++
			if written == len(filename) {
				break
			}
		}
	}
	return string(filename) + extension, nil
}

func postObjectKey(filename string) string {
	return "posts/" + filename
}

func postImageURL(publicBaseURL, objectKey string) string {
	return strings.TrimRight(publicBaseURL, "/") + "/" + objectKey
}

func validPostFilename(filename string) bool {
	extensionIndex := strings.LastIndexByte(filename, '.')
	if extensionIndex != postFilenameLength {
		return false
	}
	switch filename[extensionIndex:] {
	case ".jpg", ".png", ".gif", ".webp", ".avif":
	default:
		return false
	}
	for _, character := range filename[:extensionIndex] {
		if !((character >= 'A' && character <= 'Z') ||
			(character >= 'a' && character <= 'z') ||
			(character >= '0' && character <= '9')) {
			return false
		}
	}
	return true
}

func postImageObjectKey(filePath, fileName, publicBaseURL string) (string, error) {
	if filePath == "" && fileName == "" {
		return "", nil
	}
	if !validPostFilename(fileName) {
		return "", errInvalidPostImageEntry
	}

	objectKey := postObjectKey(fileName)
	if filePath != postImageURL(publicBaseURL, objectKey) {
		return "", errInvalidPostImageEntry
	}
	return objectKey, nil
}

func postImageContentType(extension string) string {
	switch extension {
	case ".jpg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	default:
		return "application/octet-stream"
	}
}

type r2ObjectStorage struct {
	client        *s3.Client
	bucket        string
	publicBaseURL string
}

var (
	r2StorageOnce     sync.Once
	r2StorageInstance *r2ObjectStorage
	r2StorageErr      error
)

func getR2ObjectStorage(ctx context.Context) (*r2ObjectStorage, error) {
	r2StorageOnce.Do(func() {
		bucket := strings.TrimSpace(os.Getenv("R2_BUCKET"))
		accessKeyID := strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID"))
		secretAccessKey := strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY"))
		endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("R2_ENDPOINT")), "/")
		if endpoint == "" {
			accountID := strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID"))
			if accountID != "" {
				endpoint = "https://" + accountID + ".r2.cloudflarestorage.com"
			}
		}
		if bucket == "" || accessKeyID == "" || secretAccessKey == "" || endpoint == "" {
			r2StorageErr = errors.New("R2 configuration is incomplete; set R2_BUCKET, R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY, and R2_ENDPOINT or R2_ACCOUNT_ID")
			return
		}

		endpointURL, err := url.Parse(endpoint)
		if err != nil || endpointURL.Scheme != "https" || endpointURL.Host == "" || endpointURL.Path != "" || endpointURL.RawQuery != "" || endpointURL.Fragment != "" {
			r2StorageErr = errors.New("R2_ENDPOINT must be an HTTPS origin without a path")
			return
		}

		publicBaseURL := strings.TrimSpace(os.Getenv("R2_PUBLIC_BASE_URL"))
		if publicBaseURL == "" {
			publicBaseURL = PostCDNBaseURL
		}
		publicURL, err := url.Parse(publicBaseURL)
		if err != nil || publicURL.Scheme != "https" || publicURL.Host == "" || (publicURL.Path != "" && publicURL.Path != "/") || publicURL.RawQuery != "" || publicURL.Fragment != "" {
			r2StorageErr = errors.New("R2_PUBLIC_BASE_URL must be an HTTPS URL without a query or fragment")
			return
		}

		awsConfig, err := awsconfig.LoadDefaultConfig(
			ctx,
			awsconfig.WithRegion("auto"),
			awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(accessKeyID, secretAccessKey, "")),
		)
		if err != nil {
			r2StorageErr = fmt.Errorf("load R2 client configuration: %w", err)
			return
		}

		r2StorageInstance = &r2ObjectStorage{
			client: s3.NewFromConfig(awsConfig, func(options *s3.Options) {
				options.BaseEndpoint = aws.String(endpoint)
				options.UsePathStyle = true
			}),
			bucket:        bucket,
			publicBaseURL: strings.TrimRight(publicBaseURL, "/"),
		}
	})

	return r2StorageInstance, r2StorageErr
}

func savePostImage(ctx context.Context, fileHeader *multipart.FileHeader) (objectKey, publicURL, fileName string, err error) {
	if fileHeader.Size > maxPostImageSize {
		return "", "", "", errPostImageTooLarge
	}

	source, err := fileHeader.Open()
	if err != nil {
		return "", "", "", err
	}
	defer source.Close()

	header := make([]byte, 512)
	headerSize, readErr := io.ReadFull(source, header)
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		return "", "", "", readErr
	}
	extension, ok := postImageExtension(header[:headerSize])
	if !ok {
		return "", "", "", errUnsupportedImage
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return "", "", "", err
	}

	storage, err := getR2ObjectStorage(ctx)
	if err != nil {
		return "", "", "", err
	}
	filename, err := randomPostFilename(extension)
	if err != nil {
		return "", "", "", err
	}
	objectKey = postObjectKey(filename)
	_, err = storage.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(storage.bucket),
		Key:           aws.String(objectKey),
		Body:          source,
		ContentLength: aws.Int64(fileHeader.Size),
		ContentType:   aws.String(postImageContentType(extension)),
		CacheControl:  aws.String("public, max-age=31536000, immutable"),
	})
	if err != nil {
		cleanupContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if cleanupErr := deletePostImage(cleanupContext, objectKey); cleanupErr != nil {
			log.Printf("Failed to clean up R2 object after upload error %q: %v", objectKey, cleanupErr)
		}
		return "", "", "", err
	}

	return objectKey, postImageURL(storage.publicBaseURL, objectKey), filename, nil
}

func deletePostImageWithStorage(ctx context.Context, storage *r2ObjectStorage, objectKey string) error {
	_, err := storage.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(storage.bucket),
		Key:    aws.String(objectKey),
	})
	return err
}

func deletePostImage(ctx context.Context, objectKey string) error {
	storage, err := getR2ObjectStorage(ctx)
	if err != nil {
		return err
	}
	return deletePostImageWithStorage(ctx, storage, objectKey)
}

func ListPosts(c *gin.Context) {

	rows, err := conn.Query(c.Request.Context(), "SELECT post_id, user_id, display_name, title, COALESCE(contents, 'null'), created_at, file_path, updated_at, file_name FROM public.cms_posts order by created_at desc")
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch posts"})
		return
	}
	defer rows.Close()

	posts := make([]Post, 0)
	for rows.Next() {
		var u Post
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

func GetPostByID(c *gin.Context) {
	postID, ok := parsePostID(c)
	if !ok {
		return
	}

	rows, err := conn.Query(c.Request.Context(), "SELECT post_id, user_id, display_name, title, COALESCE(contents, 'null'), created_at, file_path, updated_at, file_name FROM public.cms_posts WHERE post_id = $1", postID)
	if err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch post"})
		return
	}
	defer rows.Close()

	post := Post{}
	if rows.Next() {
		if err := rows.Scan(&post.PostID, &post.UserID, &post.DisplayName, &post.Title, &post.Contents, &post.CreatedAt, &post.FilePath, &post.UpdatedAt, &post.FileName); err != nil {
			log.Printf("Query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch post"})
			return
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("Query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch post"})
		return
	}
	if post.PostID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Post not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"post": post})
}

func CreatePost(c *gin.Context) {
	var request struct {
		UserID      int64  `json:"user_id"`
		DisplayName string `json:"display_name"`
		Title       string `json:"title"`
		Contents    string `json:"contents"`
		FilePath    string `json:"file_path"`
		FileName    string `json:"file_name"`
	}

	var uploadedObjectKey string
	cleanupUploadedImage := func() {
		if uploadedObjectKey == "" {
			return
		}
		cleanupContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := deletePostImage(cleanupContext, uploadedObjectKey); err != nil {
			log.Printf("Failed to clean up R2 object %q: %v", uploadedObjectKey, err)
		}
	}

	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request content type"})
		return
	}

	switch mediaType {
	case "multipart/form-data":
		// Allow multipart overhead and form fields while enforcing the image-specific limit below.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPostImageSize+(1<<20))
		if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Image exceeds the 10 MiB size limit"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid multipart request"})
			return
		}
		if c.Request.MultipartForm != nil {
			defer c.Request.MultipartForm.RemoveAll()
		}

		request.DisplayName = c.PostForm("display_name")
		request.Title = c.PostForm("title")
		request.Contents = c.PostForm("contents")
		if strings.TrimSpace(request.DisplayName) == "" || strings.TrimSpace(request.Title) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "A non-empty display_name and title are required"})
			return
		}
		fileHeader, err := c.FormFile("file")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "An image file is required"})
			return
		}
		uploadedObjectKey, request.FilePath, request.FileName, err = savePostImage(c.Request.Context(), fileHeader)
		if err != nil {
			switch {
			case errors.Is(err, errPostImageTooLarge):
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Image exceeds the 10 MiB size limit"})
			case errors.Is(err, errUnsupportedImage):
				c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "Unsupported image format"})
			default:
				log.Printf("Upload failed: %v", err)
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to store image"})
			}
			return
		}
	case "application/json":
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
			return
		}
	default:
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "Content-Type must be application/json or multipart/form-data"})
		return
	}

	request.UserID = postUserID(c)
	if strings.TrimSpace(request.Title) == "" {
		cleanupUploadedImage()
		c.JSON(http.StatusBadRequest, gin.H{"error": "A non-empty title is required"})
		return
	}

	var postID int64
	err = conn.QueryRow(c.Request.Context(), "INSERT INTO public.cms_posts (user_id, display_name, title, contents, file_path, file_name) VALUES ($1, $2, $3, $4, $5, $6) RETURNING post_id", request.UserID, request.DisplayName, request.Title, request.Contents, request.FilePath, request.FileName).Scan(&postID)
	if err != nil {
		cleanupUploadedImage()
		log.Printf("Insert failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create post"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Post created successfully",
		"post_id": postID,
	})
}

func UpdatePost(c *gin.Context) {
	postID, ok := parsePostID(c)
	if !ok {
		return
	}

	var request struct {
		UserID      *int64  `json:"user_id"`
		DisplayName *string `json:"display_name"`
		Title       *string `json:"title"`
		Contents    *string `json:"contents"`
		FilePath    *string `json:"file_path"`
		FileName    *string `json:"file_name"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}
	if request.UserID != nil && *request.UserID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}
	if request.Title != nil && strings.TrimSpace(*request.Title) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Title cannot be empty"})
		return
	}

	updates := make([]string, 0, 6)
	args := make([]any, 0, 7)
	addUpdate := func(column string, value any) {
		args = append(args, value)
		updates = append(updates, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if request.UserID != nil {
		addUpdate("user_id", *request.UserID)
	}
	if request.DisplayName != nil {
		addUpdate("display_name", *request.DisplayName)
	}
	if request.Title != nil {
		addUpdate("title", *request.Title)
	}
	if request.Contents != nil {
		addUpdate("contents", *request.Contents)
	}
	if request.FilePath != nil {
		addUpdate("file_path", *request.FilePath)
	}
	if request.FileName != nil {
		addUpdate("file_name", *request.FileName)
	}
	if len(updates) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "At least one field must be provided"})
		return
	}

	updates = append(updates, "updated_at = CURRENT_TIMESTAMP")
	args = append(args, postID)
	query := "UPDATE public.cms_posts SET " + strings.Join(updates, ", ") + fmt.Sprintf(" WHERE post_id = $%d", len(args))
	result, err := conn.Exec(c.Request.Context(), query, args...)
	if err != nil {
		log.Printf("Update failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update post"})
		return
	}
	if result.RowsAffected() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Post not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Post updated successfully"})
}

func DeletePost(c *gin.Context) {
	postID, ok := parsePostID(c)
	if !ok {
		return
	}

	ctx := c.Request.Context()
	tx, err := conn.Begin(ctx)
	if err != nil {
		log.Printf("Delete transaction failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete post"})
		return
	}
	defer tx.Rollback(context.Background())

	var filePath, fileName string
	err = tx.QueryRow(ctx, "SELECT COALESCE(file_path, ''), COALESCE(file_name, '') FROM public.cms_posts WHERE post_id = $1 FOR UPDATE", postID).Scan(&filePath, &fileName)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Post not found"})
		return
	}
	if err != nil {
		log.Printf("Failed to read post image metadata: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete post"})
		return
	}

	if filePath != "" || fileName != "" {
		storage, err := getR2ObjectStorage(ctx)
		if err != nil {
			log.Printf("R2 configuration error during post deletion: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete post image"})
			return
		}
		objectKey, err := postImageObjectKey(filePath, fileName, storage.publicBaseURL)
		if err != nil {
			log.Printf("Refusing to delete R2 object for post %d: %v", postID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Post image metadata is invalid"})
			return
		}
		if objectKey != "" {
			if err := deletePostImageWithStorage(ctx, storage, objectKey); err != nil {
				log.Printf("Failed to delete R2 object %q: %v", objectKey, err)
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete post image"})
				return
			}
		}
	}

	if _, err := tx.Exec(ctx, "DELETE FROM public.cms_posts WHERE post_id = $1", postID); err != nil {
		log.Printf("Database delete failed after R2 image deletion for post %d: %v", postID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete post"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("Database commit failed after R2 image deletion for post %d: %v", postID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete post"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Post deleted successfully"})
}
