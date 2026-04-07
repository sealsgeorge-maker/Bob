package helpers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/commands/helpers/archive"
	"gitlab.com/gitlab-org/gitlab-runner/commands/helpers/meter"
	"gitlab.com/gitlab-org/gitlab-runner/common"
	url_helpers "gitlab.com/gitlab-org/gitlab-runner/helpers/url"
	"gitlab.com/gitlab-org/gitlab-runner/log"

	"gocloud.dev/blob"
	_ "gocloud.dev/blob/azureblob" // Needed to register the Azure driver
	_ "gocloud.dev/blob/s3blob"    // Needed to register the AWS S3 driver
	"gocloud.dev/gcerrors"
)

type CacheExtractorCommand struct {
	retryHelper
	meter.TransferMeterCommand

	File                string `long:"file" description:"The file containing your cache artifacts"`
	URL                 string `long:"url" description:"URL of remote cache resource"`
	GoCloudURL          string `long:"gocloud-url" description:"Go Cloud URL of remote cache resource (requires credentials)"`
	AlternateURL        string `long:"alternate-url" description:"(temporary) Alternate pre-signed URL of remote cache resource"`
	AlternateGoCloudURL string `long:"alternate-gocloud-url" description:"(temporary) Alternate Go Cloud URL of remote cache resource"`
	Timeout             int    `long:"timeout" description:"Overall timeout for cache downloading request (in minutes)"`
	EnvFile             string `long:"env-file" description:"Filename containing environment variables to read"`

	client *CacheClient
	mux    *blob.URLMux
}

func NewCacheExtractorCommand() cli.Command {
	return common.NewCommand(
		"cache-extractor",
		"download and extract cache artifacts (internal)",
		&CacheExtractorCommand{
			retryHelper: retryHelper{
				Retry:     2,
				RetryTime: time.Second,
			},
		},
	)
}

func (c *CacheExtractorCommand) getClient() *CacheClient {
	if c.client == nil {
		c.client = NewCacheClient(c.Timeout)
	}

	return c.client
}

// fetchPresignedTimestamp issues a HEAD request to retrieve the Last-Modified timestamp of a presigned URL.
// Returns time.Time{} and an error if the request fails, the resource is not found, or the Last-Modified header is missing or malformed.
func (c *CacheExtractorCommand) fetchPresignedTimestamp(rawURL string) (time.Time, error) {
	resp, err := c.getClient().Head(rawURL)
	if err != nil {
		return time.Time{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return time.Time{}, os.ErrNotExist
	}

	if resp.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}

	t, err := http.ParseTime(resp.Header.Get("Last-Modified"))
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to parse Last-Modified header: %w", err)
	}
	return t, nil
}

// selectPresignedURL compares the Last-Modified timestamps of the primary and alternate presigned URLs
// and returns whichever refers to the newer blob. Falls back to the primary URL on any error.
func (c *CacheExtractorCommand) selectPresignedURL() string {
	if c.AlternateURL == "" {
		return c.URL
	}

	primaryTime, primaryErr := c.fetchPresignedTimestamp(c.URL)
	alternateTime, alternateErr := c.fetchPresignedTimestamp(c.AlternateURL)

	log := logrus.WithFields(logrus.Fields{
		"primary_url":        url_helpers.CleanURL(c.URL),
		"alternate_url":      url_helpers.CleanURL(c.AlternateURL),
		"primary_modified":   primaryTime,
		"alternate_modified": alternateTime,
	})

	switch {
	case primaryErr != nil && alternateErr == nil:
		log.Infoln("Selecting alternate cache URL: primary not available")
		return c.AlternateURL
	case primaryErr == nil && alternateErr == nil && alternateTime.After(primaryTime):
		log.Infoln("Selecting alternate cache URL: newer timestamp")
		return c.AlternateURL
	default:
		log.Infoln("Selecting primary cache URL")
		return c.URL
	}
}

func checkIfUpToDate(path string, resp *http.Response) (bool, time.Time) {
	date, _ := time.Parse(http.TimeFormat, resp.Header.Get("Last-Modified"))
	return isLocalCacheFileUpToDate(path, date), date
}

func isLocalCacheFileUpToDate(path string, date time.Time) bool {
	fi, _ := os.Lstat(path)
	return fi != nil && !date.After(fi.ModTime())
}

func getRemoteCacheSize(resp *http.Response) int64 {
	length, _ := strconv.Atoi(resp.Header.Get("Content-Length"))
	if length <= 0 {
		return meter.UnknownTotalSize
	}

	return int64(length)
}

func (c *CacheExtractorCommand) download(_ int) error {
	err := os.MkdirAll(filepath.Dir(c.File), 0o700)
	if err != nil {
		return err
	}

	if c.GoCloudURL != "" {
		return c.handleGoCloudURL()
	}

	return c.handlePresignedURL()
}

func (c *CacheExtractorCommand) getCache(rawURL string) (*http.Response, error) {
	resp, err := c.getClient().Get(rawURL)
	if err != nil {
		return nil, retryableErr{err: err}
	}

	if resp.StatusCode == http.StatusNotFound {
		_ = resp.Body.Close()
		return nil, os.ErrNotExist
	}

	return resp, retryOnServerError(resp)
}

func (c *CacheExtractorCommand) handlePresignedURL() error {
	selectedURL := c.selectPresignedURL()

	resp, err := c.getCache(selectedURL)
	if err != nil {
		return err
	}

	// Close() is checked properly below, where the file handling is being finalized
	defer func() { _ = resp.Body.Close() }()

	upToDate, date := checkIfUpToDate(c.File, resp)
	if upToDate {
		logrus.Infoln(filepath.Base(c.File), "is up to date")
		return nil
	}

	etag := resp.Header.Get("ETag")
	cleanedURL := url_helpers.CleanURL(selectedURL)
	contentLength := getRemoteCacheSize(resp)

	return c.downloadAndSaveCache(resp.Body, date, etag, cleanedURL, contentLength, headersToCacheMetadata(resp.Header))
}

// resolveGoCloudSource opens the primary GoCloud bucket and the alternate bucket (if configured),
// selects between them based on availability and timestamp, and returns the selected bucket,
// object name, GoCloud URL, and a cleanup function to close all opened buckets.
func (c *CacheExtractorCommand) resolveGoCloudSource(ctx context.Context) (*blob.Bucket, string, string, func(), error) {
	u, err := url.Parse(c.GoCloudURL)
	if err != nil {
		return nil, "", "", func() {}, err
	}

	objectName := strings.TrimLeft(u.Path, "/")
	if objectName == "" {
		return nil, "", "", func() {}, fmt.Errorf("no object name provided")
	}

	b, err := c.mux.OpenBucket(ctx, c.GoCloudURL)
	if err != nil {
		return nil, "", "", func() {}, err
	}

	altB, altObjectName, altErr := c.openAlternateGoCloudBucket(ctx)
	if altErr != nil {
		logrus.WithError(altErr).Warningln("Failed to open alternate GoCloud cache bucket")
		return b, objectName, c.GoCloudURL, func() { _ = b.Close() }, nil
	}
	if altB == nil {
		return b, objectName, c.GoCloudURL, func() { _ = b.Close() }, nil
	}

	selectedBucket, selectedObjectName := c.selectGoCloudSource(ctx, b, objectName, altB, altObjectName)
	selectedGoCloudURL := c.GoCloudURL
	if selectedBucket != b {
		selectedGoCloudURL = c.AlternateGoCloudURL
	}
	return selectedBucket, selectedObjectName, selectedGoCloudURL, func() {
		_ = b.Close()
		_ = altB.Close()
	}, nil
}

// openAlternateGoCloudBucket parses c.AlternateGoCloudURL, opens the bucket, and returns the bucket
// and object name. Returns nil bucket (and no error) when AlternateGoCloudURL is not set.
func (c *CacheExtractorCommand) openAlternateGoCloudBucket(ctx context.Context) (*blob.Bucket, string, error) {
	if c.AlternateGoCloudURL == "" {
		return nil, "", nil
	}
	altU, err := url.Parse(c.AlternateGoCloudURL)
	if err != nil {
		return nil, "", err
	}
	altObjectName := strings.TrimLeft(altU.Path, "/")
	if altObjectName == "" {
		return nil, "", fmt.Errorf("no object name in alternate GoCloud URL")
	}
	altB, err := c.mux.OpenBucket(ctx, c.AlternateGoCloudURL)
	return altB, altObjectName, err
}

// selectGoCloudSource compares the ModTime of the primary and alternate GoCloud objects and returns
// the bucket and object name for the newer blob. Falls back to the primary on any error.
func (c *CacheExtractorCommand) selectGoCloudSource(
	ctx context.Context,
	primaryBucket *blob.Bucket, primaryObject string,
	alternateBucket *blob.Bucket, alternateObject string,
) (*blob.Bucket, string) {
	primaryAttrs, primaryErr := primaryBucket.Attributes(ctx, primaryObject)
	alternateAttrs, alternateErr := alternateBucket.Attributes(ctx, alternateObject)

	log := logrus.WithFields(logrus.Fields{
		"primary_object":   primaryObject,
		"alternate_object": alternateObject,
	})

	switch {
	case primaryErr != nil && alternateErr == nil:
		log.Infoln("Selecting alternate GoCloud cache: primary not available")
		return alternateBucket, alternateObject
	case primaryErr == nil && alternateErr == nil && alternateAttrs.ModTime.After(primaryAttrs.ModTime):
		log.WithFields(logrus.Fields{
			"primary_modified":   primaryAttrs.ModTime,
			"alternate_modified": alternateAttrs.ModTime,
		}).Infoln("Selecting alternate GoCloud cache: newer timestamp")
		return alternateBucket, alternateObject
	default:
		log.Infoln("Selecting primary GoCloud cache")
		return primaryBucket, primaryObject
	}
}

func (c *CacheExtractorCommand) handleGoCloudURL() error {
	if c.mux == nil {
		c.mux = blob.DefaultURLMux()
	}

	ctx, cancelWrite := context.WithCancel(context.Background())
	defer cancelWrite()

	if err := loadEnvFile(c.EnvFile); err != nil {
		return err
	}

	selectedBucket, selectedObjectName, selectedGoCloudURL, cleanup, err := c.resolveGoCloudSource(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	attrs, err := selectedBucket.Attributes(ctx, selectedObjectName)
	if err != nil {
		// Ignore 404 errors
		if gcerrors.Code(err) == gcerrors.NotFound {
			return nil
		}
		// GoCloud returns the Unknown code at the moment when Forbidden is returned until
		// https://github.com/google/go-cloud/pull/3663 is merged.
		if strings.HasPrefix(c.GoCloudURL, "s3") && strings.Contains(err.Error(), "StatusCode: 403") {
			return fmt.Errorf("%w: This 403 is expected if the file doesn't exist. See the behavior of HeadObject without s3::ListBucket permissions (https://docs.aws.amazon.com/AmazonS3/latest/API/API_HeadObject.html).", err)
		}
		return err
	}

	if isLocalCacheFileUpToDate(c.File, attrs.ModTime) {
		logrus.Infoln(filepath.Base(c.File), "is up to date")
		return nil
	}

	reader, err := selectedBucket.NewReader(ctx, selectedObjectName, nil)
	if err != nil {
		return err
	}
	defer reader.Close()

	cleanedURL := url_helpers.CleanURL(selectedGoCloudURL)

	return c.downloadAndSaveCache(reader, attrs.ModTime, attrs.ETag, cleanedURL, attrs.Size, attrs.Metadata)
}

func (c *CacheExtractorCommand) downloadAndSaveCache(reader io.Reader, date time.Time, etag, cleanedURL string, contentLength int64, metadata map[string]string) error {
	file, err := os.CreateTemp(filepath.Dir(c.File), "cache")
	if err != nil {
		return err
	}

	defer func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}()

	// For legacy purposes, caches written to disk use the extension `.zip`
	// even when a different compression format is used. To avoid confusion,
	// we avoid the extension name in logs.
	name := strings.TrimSuffix(filepath.Base(c.File), filepath.Ext(c.File))

	if etag != "" {
		logrus.WithField("ETag", etag).Infoln("Downloading", name, "from", cleanedURL)
	} else {
		logrus.Infoln("Downloading", name, "from", cleanedURL)
	}

	writer := meter.NewWriter(
		file,
		c.TransferMeterFrequency,
		meter.LabelledRateFormat(os.Stdout, "Downloading cache", contentLength),
	)

	defer func() { _ = writer.Close() }()

	_, err = io.Copy(writer, reader)
	if err != nil {
		return retryableErr{err: err}
	}

	err = os.Chtimes(file.Name(), time.Now(), date)
	if err != nil {
		return err
	}

	err = writer.Close()
	if err != nil {
		return err
	}

	if err := os.Rename(file.Name(), c.File); err != nil {
		return fmt.Errorf("renaming: %w", err)
	}

	return writeCacheMetadataFile(c.File, metadata)
}

func (c *CacheExtractorCommand) Execute(cliContext *cli.Context) {
	log.SetRunnerFormatter()

	wd, err := os.Getwd()
	if err != nil {
		logrus.Fatalln("Unable to get working directory")
	}

	if c.File == "" {
		warningln("Missing cache file")
	}

	if c.URL != "" || c.GoCloudURL != "" {
		err := c.doRetry(c.download)
		if err != nil {
			warningln(err)
		}
	} else {
		logrus.Infoln(
			"No URL provided, cache will not be downloaded from shared cache server. " +
				"Instead a local version of cache will be extracted.")
	}

	f, size, format, err := openArchive(c.File)
	if os.IsNotExist(err) {
		warningln("Cache file does not exist")
	}
	if err != nil {
		logrus.Fatalln(err)
	}
	defer f.Close()

	extractor, err := archive.NewExtractor(format, f, size, wd)
	if err != nil {
		logrus.Fatalln(err)
	}

	err = extractor.Extract(context.Background())
	if err != nil {
		logrus.Fatalln(err)
	}
}

func warningln(args interface{}) {
	logrus.Warningln(args)
	logrus.Exit(1)
}
