package controllers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

func objectAt(key string, size int64, modified time.Time) types.Object {
	return types.Object{
		Key:          aws.String(key),
		Size:         aws.Int64(size),
		LastModified: aws.Time(modified),
	}
}

func TestExtensionBucket(t *testing.T) {
	cases := map[string]string{
		"posts/abc.jpg":        ".jpg",
		"posts/IMG.JPG":        ".jpg",
		"posts/archive.tar.gz": ".gz",
		"posts/README":         noExtensionBucket,
		"top-level.webp":       ".webp",
	}
	for key, want := range cases {
		if got := extensionBucket(key); got != want {
			t.Errorf("extensionBucket(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestPrefixBucket(t *testing.T) {
	cases := map[string]string{
		"posts/abc.jpg":  "posts/",
		"photo.png":      rootPrefixBucket,
		"/avatars/a.png": "avatars/",
		"":               rootPrefixBucket,
	}
	for key, want := range cases {
		if got := prefixBucket(key); got != want {
			t.Errorf("prefixBucket(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestBuildR2MetricsAggregatesListing(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	objects := []types.Object{
		objectAt("posts/a.jpg", 100, now.Add(-12*time.Hour)),        // < 1 day
		objectAt("posts/b.png", 200, now.Add(-10*24*time.Hour)),     // 1-30 days
		objectAt("posts/c.jpg", 0, now.Add(-100*24*time.Hour)),      // 31-365 days
		objectAt("backup/old.bin", 400, now.Add(-400*24*time.Hour)), // > 365 days
		objectAt("loose", 300, now.Add(-2*24*time.Hour)),            // 1-30 days, no extension
	}

	result := buildR2Metrics(objects, now)

	if result.ObjectCount != 5 {
		t.Fatalf("ObjectCount = %d, want 5", result.ObjectCount)
	}
	if result.PayloadSize != 1000 {
		t.Fatalf("PayloadSize = %d, want 1000", result.PayloadSize)
	}
	if result.AverageObjectSize != 200 {
		t.Fatalf("AverageObjectSize = %d, want 200", result.AverageObjectSize)
	}
	if result.ZeroByteObjectCount != 1 {
		t.Fatalf("ZeroByteObjectCount = %d, want 1", result.ZeroByteObjectCount)
	}
	if result.LargestObject.Key != "backup/old.bin" || result.LargestObject.Size != 400 {
		t.Fatalf("LargestObject = %+v, want backup/old.bin (400)", result.LargestObject)
	}
	if result.NewestObject.Key != "posts/a.jpg" {
		t.Fatalf("NewestObject = %q, want posts/a.jpg", result.NewestObject.Key)
	}
	if result.OldestObject.Key != "backup/old.bin" {
		t.Fatalf("OldestObject = %q, want backup/old.bin", result.OldestObject.Key)
	}
	if got := result.SizeByExtension[".jpg"]; got != 100 {
		t.Fatalf("SizeByExtension[.jpg] = %d, want 100", got)
	}
	if got := result.CountByExtension[".jpg"]; got != 2 {
		t.Fatalf("CountByExtension[.jpg] = %d, want 2", got)
	}
	if got := result.SizeByExtension[noExtensionBucket]; got != 300 {
		t.Fatalf("SizeByExtension[%q] = %d, want 300", noExtensionBucket, got)
	}
	if got := result.SizeByPrefix["posts/"]; got != 300 {
		t.Fatalf("SizeByPrefix[posts/] = %d, want 300", got)
	}
	if got := result.SizeByPrefix["backup/"]; got != 400 {
		t.Fatalf("SizeByPrefix[backup/] = %d, want 400", got)
	}
	if got := result.SizeByPrefix[rootPrefixBucket]; got != 300 {
		t.Fatalf("SizeByPrefix[%q] = %d, want 300", rootPrefixBucket, got)
	}

	wantAge := R2AgeDistribution{LessThanOneDay: 1, OneToThirtyDays: 2, ThirtyToThreeSixtyFiveDays: 1, OverThreeSixtyFiveDays: 1}
	if result.AgeDistribution != wantAge {
		t.Fatalf("AgeDistribution = %+v, want %+v", result.AgeDistribution, wantAge)
	}

	if len(result.TopLargestObjects) != 5 {
		t.Fatalf("TopLargestObjects length = %d, want 5", len(result.TopLargestObjects))
	}
	for i := 1; i < len(result.TopLargestObjects); i++ {
		if result.TopLargestObjects[i-1].Size < result.TopLargestObjects[i].Size {
			t.Fatalf("TopLargestObjects not sorted descending at index %d", i)
		}
	}
}

func TestBuildR2MetricsAgeBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	objects := []types.Object{
		objectAt("exactly-1d", 1, now.Add(-24*time.Hour)),
		objectAt("exactly-30d", 1, now.Add(-30*24*time.Hour)),
		objectAt("exactly-365d", 1, now.Add(-365*24*time.Hour)),
	}

	result := buildR2Metrics(objects, now)
	want := R2AgeDistribution{OneToThirtyDays: 1, ThirtyToThreeSixtyFiveDays: 1, OverThreeSixtyFiveDays: 1}
	if result.AgeDistribution != want {
		t.Fatalf("AgeDistribution = %+v, want %+v", result.AgeDistribution, want)
	}
}

func TestBuildR2MetricsTruncatesTopObjects(t *testing.T) {
	now := time.Now().UTC()
	objects := make([]types.Object, 0, 25)
	for i := 0; i < 25; i++ {
		objects = append(objects, objectAt("posts/obj", int64(i), now))
	}

	result := buildR2Metrics(objects, now)
	if len(result.TopLargestObjects) != r2MetricsTopObjects {
		t.Fatalf("TopLargestObjects length = %d, want %d", len(result.TopLargestObjects), r2MetricsTopObjects)
	}
	if result.TopLargestObjects[0].Size != 24 {
		t.Fatalf("largest top object size = %d, want 24", result.TopLargestObjects[0].Size)
	}
}

func TestBuildR2MetricsEmptyBucket(t *testing.T) {
	result := buildR2Metrics(nil, time.Now().UTC())
	if result.ObjectCount != 0 || result.PayloadSize != 0 || result.AverageObjectSize != 0 {
		t.Fatalf("empty bucket produced non-zero metrics: %+v", result)
	}
	if result.TopLargestObjects == nil {
		t.Fatal("TopLargestObjects must be an empty slice, not nil")
	}
	if result.LargestObject.Key != "" || result.LargestObject.Size != 0 {
		t.Fatalf("LargestObject = %+v, want zero value", result.LargestObject)
	}
}

type fakeLister struct {
	pages [][]types.Object
	calls int
	err   error
}

func (fake *fakeLister) ListObjectsV2(_ context.Context, params *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	if fake.err != nil {
		return nil, fake.err
	}
	page := fake.pages[fake.calls]
	fake.calls++
	output := &s3.ListObjectsV2Output{Contents: page}
	if fake.calls < len(fake.pages) {
		output.IsTruncated = aws.Bool(true)
		output.NextContinuationToken = aws.String("next")
	}
	return output, nil
}

func TestListAllObjectsPagesThroughBucket(t *testing.T) {
	fake := &fakeLister{pages: [][]types.Object{
		{objectAt("a", 1, time.Now())},
		{objectAt("b", 2, time.Now())},
		{objectAt("c", 3, time.Now())},
	}}

	objects, err := listAllObjects(context.Background(), fake, "bucket")
	if err != nil {
		t.Fatalf("listAllObjects() error = %v", err)
	}
	if len(objects) != 3 {
		t.Fatalf("len(objects) = %d, want 3", len(objects))
	}
	if fake.calls != 3 {
		t.Fatalf("listing calls = %d, want 3", fake.calls)
	}
}

func TestListAllObjectsPropagatesError(t *testing.T) {
	fake := &fakeLister{err: errors.New("boom")}
	if _, err := listAllObjects(context.Background(), fake, "bucket"); err == nil {
		t.Fatal("listAllObjects() did not return the listing error")
	}
}
