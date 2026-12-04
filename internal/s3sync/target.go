package s3sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Options describes the source, S3 destination, and optional credentials.
type Options struct {
	Source          string `json:"source"`
	Bucket          string `json:"bucket"`
	Prefix          string `json:"prefix"`
	Region          string `json:"region"`
	Endpoint        string `json:"endpoint"`
	Profile         string `json:"profile"`
	PathStyle       bool   `json:"pathStyle"`
	AccessKeyID     string `json:"-"`
	SecretAccessKey string `json:"-"`
}

// Validate checks the options before opening the source or connecting to S3.
func (opts Options) Validate() error {
	prefix := strings.TrimRight(opts.Prefix, "/")
	if opts.Bucket == "" || strings.ContainsAny(opts.Bucket, "/\\ \t\r\n") || strings.TrimSpace(prefix) == "" || len(prefix) >= 1023 || !utf8.ValidString(prefix) {
		return errors.New("set a valid S3 bucket and prefix")
	}
	if opts.Endpoint != "" {
		u, err := url.Parse(opts.Endpoint)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(opts.Endpoint, "#") {
			return errors.New("S3 endpoint must be an HTTP or HTTPS URL without credentials, query, or fragment")
		}
	}
	if (opts.AccessKeyID == "") != (opts.SecretAccessKey == "") {
		return errors.New("enter both the Access Key ID and the Secret Access Key")
	}
	return nil
}

// Run synchronizes one source to S3 and returns counts, a command exit code, and any overall error.
func Run(ctx context.Context, opts Options, log io.Writer) (*Counts, int, error) {
	if err := opts.Validate(); err != nil {
		return nil, 2, err
	}
	source := opts.Source
	if source == "" {
		var err error
		source, err = desktopPath()
		if err != nil {
			return nil, 1, fmt.Errorf("locate desktop: %w", err)
		}
	}
	info, err := os.Stat(source)
	if err != nil {
		return nil, 1, fmt.Errorf("read source directory: %w", err)
	}
	if !info.IsDir() {
		return nil, 2, errors.New("the source must be a directory")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, 1, fmt.Errorf("open source directory: %w", err)
	}
	defer root.Close()

	load := []func(*config.LoadOptions) error{config.WithRegion(opts.Region)}
	if opts.Profile != "" {
		load = append(load, config.WithSharedConfigProfile(opts.Profile))
	}
	if opts.AccessKeyID != "" {
		load = append(load, config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(opts.AccessKeyID, opts.SecretAccessKey, "")))
	}
	cfg, err := config.LoadDefaultConfig(ctx, load...)
	if err != nil {
		return nil, 1, fmt.Errorf("load AWS configuration: %w", err)
	}
	if cfg.Region == "" {
		return nil, 2, errors.New("set the S3 region or configure AWS_REGION")
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if opts.Endpoint != "" {
			o.BaseEndpoint = aws.String(opts.Endpoint)
		}
		o.UsePathStyle = opts.PathStyle
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	counts, err := syncFiles(ctx, client, root, opts.Bucket, strings.TrimRight(opts.Prefix, "/")+"/", log)
	if err != nil || counts.Failed != 0 {
		return &counts, 1, err
	}
	return &counts, 0, nil
}
