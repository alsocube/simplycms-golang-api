package controllers

import (
	"context"
	"log"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/gin-gonic/gin"
)

const (
	r2MetricsPageSize   = 1000
	r2MetricsTopObjects = 10
	r2MetricsCacheTTL   = 60 * time.Second
	noExtensionBucket   = "(none)"
	rootPrefixBucket    = "(root)"
)

// R2Object describes a single object in the bucket. LastModified is RFC 3339
// and omitted for empty placeholders.
type R2Object struct {
	Key          string     `json:"key"`
	Size         int64      `json:"size"`
	LastModified *time.Time `json:"lastModified,omitempty"`
}

// R2AgeDistribution counts objects by how recently they were modified.
type R2AgeDistribution struct {
	LessThanOneDay             int `json:"lessThanOneDay"`
	OneToThirtyDays            int `json:"oneToThirtyDays"`
	ThirtyToThreeSixtyFiveDays int `json:"thirtyToThreeSixtyFiveDays"`
	OverThreeSixtyFiveDays     int `json:"overThreeSixtyFiveDays"`
}

// R2MetricsResult is the payload the admin dashboards render.
type R2MetricsResult struct {
	ObjectCount         int               `json:"objectCount"`
	PayloadSize         int64             `json:"payloadSize"`
	AverageObjectSize   int64             `json:"averageObjectSize"`
	LargestObject       R2Object          `json:"largestObject"`
	NewestObject        R2Object          `json:"newestObject"`
	OldestObject        R2Object          `json:"oldestObject"`
	ZeroByteObjectCount int               `json:"zeroByteObjectCount"`
	SizeByExtension     map[string]int64  `json:"sizeByExtension"`
	CountByExtension    map[string]int64  `json:"countByExtension"`
	SizeByPrefix        map[string]int64  `json:"sizeByPrefix"`
	TopLargestObjects   []R2Object        `json:"topLargestObjects"`
	AgeDistribution     R2AgeDistribution `json:"ageDistribution"`
}

// extensionBucket groups object keys by a lower-cased file extension.
func extensionBucket(key string) string {
	extension := strings.ToLower(path.Ext(key))
	if extension == "" {
		return noExtensionBucket
	}
	return extension
}

// prefixBucket groups object keys by their first path segment.
func prefixBucket(key string) string {
	trimmed := strings.TrimLeft(key, "/")
	separator := strings.IndexByte(trimmed, '/')
	if separator < 0 {
		return rootPrefixBucket
	}
	return trimmed[:separator] + "/"
}

// buildR2Metrics aggregates the bucket listing into the dashboard payload.
func buildR2Metrics(objects []types.Object, now time.Time) R2MetricsResult {
	result := R2MetricsResult{
		SizeByExtension:   make(map[string]int64),
		CountByExtension:  make(map[string]int64),
		SizeByPrefix:      make(map[string]int64),
		TopLargestObjects: make([]R2Object, 0, r2MetricsTopObjects),
	}

	oneDayAgo := now.Add(-24 * time.Hour)
	thirtyDaysAgo := now.Add(-30 * 24 * time.Hour)
	threeSixtyFiveDaysAgo := now.Add(-365 * 24 * time.Hour)

	// The final sort selects the largest r2MetricsTopObjects entries.
	top := make([]R2Object, 0, len(objects))
	for _, object := range objects {
		key := aws.ToString(object.Key)
		size := aws.ToInt64(object.Size)
		candidate := R2Object{Key: key, Size: size, LastModified: object.LastModified}

		result.ObjectCount++
		result.PayloadSize += size
		if size == 0 {
			result.ZeroByteObjectCount++
		}

		extension := extensionBucket(key)
		result.SizeByExtension[extension] += size
		result.CountByExtension[extension]++
		result.SizeByPrefix[prefixBucket(key)] += size

		if object.LastModified != nil {
			lastModified := object.LastModified.UTC()

			switch {
			case lastModified.After(oneDayAgo):
				result.AgeDistribution.LessThanOneDay++
			case lastModified.After(thirtyDaysAgo):
				result.AgeDistribution.OneToThirtyDays++
			case lastModified.After(threeSixtyFiveDaysAgo):
				result.AgeDistribution.ThirtyToThreeSixtyFiveDays++
			default:
				result.AgeDistribution.OverThreeSixtyFiveDays++
			}

			if result.NewestObject.LastModified == nil || lastModified.After(result.NewestObject.LastModified.UTC()) {
				result.NewestObject = candidate
			}
			if result.OldestObject.LastModified == nil || lastModified.Before(result.OldestObject.LastModified.UTC()) {
				result.OldestObject = candidate
			}
		}

		if result.LargestObject.Key == "" || size > result.LargestObject.Size {
			result.LargestObject = candidate
		}

		top = append(top, candidate)
	}

	if result.ObjectCount > 0 {
		result.AverageObjectSize = result.PayloadSize / int64(result.ObjectCount)
	}

	sort.SliceStable(top, func(i, j int) bool {
		return top[i].Size > top[j].Size
	})
	if len(top) > r2MetricsTopObjects {
		top = top[:r2MetricsTopObjects]
	}
	result.TopLargestObjects = top

	return result
}

// r2ObjectLister is the subset of the S3 client the metrics handler needs.
type r2ObjectLister interface {
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
}

// listAllObjects pages through the bucket until the listing is exhausted.
func listAllObjects(ctx context.Context, lister r2ObjectLister, bucket string) ([]types.Object, error) {
	objects := make([]types.Object, 0, r2MetricsPageSize)
	var continuationToken *string

	for {
		output, err := lister.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(bucket),
			MaxKeys:           aws.Int32(r2MetricsPageSize),
			ContinuationToken: continuationToken,
		})
		if err != nil {
			return nil, err
		}

		objects = append(objects, output.Contents...)
		if !aws.ToBool(output.IsTruncated) || output.NextContinuationToken == nil {
			break
		}
		continuationToken = output.NextContinuationToken
	}

	return objects, nil
}

type r2MetricsCache struct {
	mu         sync.Mutex
	result     *R2MetricsResult
	fetchedAt  time.Time
	refreshing bool
}

// lookup returns the cached snapshot and whether it is still fresh.
func (cache *r2MetricsCache) lookup(now time.Time) (result *R2MetricsResult, fresh bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.result == nil {
		return nil, false
	}
	return cache.result, now.Sub(cache.fetchedAt) < r2MetricsCacheTTL
}

// beginRefresh reserves the single scan slot so concurrent callers do not
// fan out into multiple full-bucket listings.
func (cache *r2MetricsCache) beginRefresh() bool {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.refreshing {
		return false
	}
	cache.refreshing = true
	return true
}

func (cache *r2MetricsCache) endRefresh() {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.refreshing = false
}

func (cache *r2MetricsCache) store(result R2MetricsResult, now time.Time) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.result = &result
	cache.fetchedAt = now
	cache.refreshing = false
}

var metricsCache = &r2MetricsCache{}

func respondWithMetrics(c *gin.Context, result *R2MetricsResult) {
	c.JSON(http.StatusOK, gin.H{"success": true, "result": result})
}

// R2Metrics computes bucket usage metrics for the admin dashboards.
func R2Metrics(c *gin.Context) {
	ctx := c.Request.Context()
	now := time.Now().UTC()

	cached, fresh := metricsCache.lookup(now)
	if fresh {
		respondWithMetrics(c, cached)
		return
	}
	if !metricsCache.beginRefresh() {
		// Another request is scanning; serve the previous snapshot rather than
		// stacking up full-bucket listings.
		if cached != nil {
			respondWithMetrics(c, cached)
			return
		}
	}

	storage, err := getR2ObjectStorage(ctx)
	if err != nil {
		metricsCache.endRefresh()
		log.Printf("R2 configuration error during metrics: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "R2 storage is not configured"})
		return
	}

	objects, err := listAllObjects(ctx, storage.client, storage.bucket)
	if err != nil {
		metricsCache.endRefresh()
		log.Printf("R2 metrics listing failed: %v", err)
		if cached != nil {
			respondWithMetrics(c, cached)
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to compute R2 metrics"})
		return
	}

	result := buildR2Metrics(objects, now)
	metricsCache.store(result, now)
	respondWithMetrics(c, &result)
}

// Ensure the S3 client satisfies the lister interface used for listing.
var _ r2ObjectLister = (*s3.Client)(nil)
