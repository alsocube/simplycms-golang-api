package models

import "time"

// Post represents a CMS post as stored in public.cms_posts.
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
