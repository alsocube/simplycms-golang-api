package controllers

import (
	"strings"
	"testing"
)

func TestRandomPostFilenameMatchesCDNConvention(t *testing.T) {
	filename, err := randomPostFilename(".jpg")
	if err != nil {
		t.Fatalf("randomPostFilename() error = %v", err)
	}

	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	base := strings.TrimSuffix(filename, ".jpg")
	if len(base) != postFilenameLength {
		t.Fatalf("filename base length = %d, want %d", len(base), postFilenameLength)
	}
	for _, character := range base {
		if !strings.ContainsRune(alphabet, character) {
			t.Fatalf("filename contains unsupported character %q", character)
		}
	}

	objectKey := postObjectKey(filename)
	if wantKey := "posts/" + filename; objectKey != wantKey {
		t.Fatalf("postObjectKey() = %q, want %q", objectKey, wantKey)
	}

	wantPath := "https://cdn.simplycms.my.id/" + objectKey
	if got := postImageURL(PostCDNBaseURL, objectKey); got != wantPath {
		t.Errorf("postImageURL() = %q, want %q", got, wantPath)
	}
}

func TestPostImageObjectKeyValidatesStoredMetadata(t *testing.T) {
	filename := strings.Repeat("a", postFilenameLength) + ".jpg"
	objectKey, err := postImageObjectKey(postImageURL(PostCDNBaseURL, postObjectKey(filename)), filename, PostCDNBaseURL)
	if err != nil {
		t.Fatalf("postImageObjectKey() error = %v", err)
	}
	if want := "posts/" + filename; objectKey != want {
		t.Errorf("postImageObjectKey() = %q, want %q", objectKey, want)
	}

	if _, err := postImageObjectKey("https://attacker.example/posts/"+filename, filename, PostCDNBaseURL); err == nil {
		t.Fatal("postImageObjectKey() accepted a URL outside the configured CDN")
	}
	if _, err := postImageObjectKey("https://cdn.simplycms.my.id/posts/other.jpg", filename, PostCDNBaseURL); err == nil {
		t.Fatal("postImageObjectKey() accepted mismatched file metadata")
	}
}
