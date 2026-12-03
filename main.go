package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

//go:generate go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -manifest watchost.manifest -o watchost_windows_amd64.syso

type syncOptions struct {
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

func main() {
	if hasDesktop && len(os.Args) == 1 {
		os.Exit(runDesktop())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var opts syncOptions
	flags := flag.NewFlagSet("watchost sync", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.Bucket, "bucket", "", "S3 bucket (required)")
	flags.StringVar(&opts.Prefix, "prefix", "", "S3 key prefix (required)")
	flags.StringVar(&opts.Region, "region", "", "S3 signing region, defaults to AWS configuration")
	flags.StringVar(&opts.Source, "source", "", "Local directory, defaults to the Windows desktop")
	flags.StringVar(&opts.Endpoint, "endpoint", "", "Custom S3 endpoint URL")
	flags.BoolVar(&opts.PathStyle, "path-style", false, "Use path-style S3 addressing")
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		flags.Usage()
		return 0
	}
	if len(args) == 0 || args[0] != "sync" {
		flags.Usage()
		return 2
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "Set a valid --bucket and --prefix. See sync --help.")
		return 2
	}
	counts, code, err := syncTarget(ctx, opts, stderr)
	if counts != nil {
		fmt.Fprintf(stdout, "Uploaded: %d | Unchanged: %d | Skipped: %d | Failed: %d\n", counts.uploaded, counts.unchanged, counts.skipped, counts.failed)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
	}
	return code
}

func (opts syncOptions) validate() error {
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

func syncTarget(ctx context.Context, opts syncOptions, log io.Writer) (*syncCounts, int, error) {
	if err := opts.validate(); err != nil {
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
	if err != nil || counts.failed != 0 {
		return &counts, 1, err
	}
	return &counts, 0, nil
}
