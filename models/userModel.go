package models

// User represents a CMS user as stored in public.cms_users.
type User struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Access   string `json:"access"`
}
