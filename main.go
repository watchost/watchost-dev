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
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("watchost sync", flag.ContinueOnError)
	flags.SetOutput(stderr)
	bucket := flags.String("bucket", "", "S3 bucket (required)")
	prefixFlag := flags.String("prefix", "", "S3 key prefix (required)")
	region := flags.String("region", "", "S3 signing region, defaults to AWS configuration")
	sourceFlag := flags.String("source", "", "Local directory, defaults to the Windows desktop")
	endpoint := flags.String("endpoint", "", "Custom S3 endpoint URL")
	pathStyle := flags.Bool("path-style", false, "Use path-style S3 addressing")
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
	prefix := strings.TrimRight(*prefixFlag, "/")
	if flags.NArg() != 0 || *bucket == "" || strings.ContainsAny(*bucket, "/\\ \t\r\n") || strings.TrimSpace(prefix) == "" || len(prefix) >= 1023 || !utf8.ValidString(prefix) {
		fmt.Fprintln(stderr, "Set a valid --bucket and --prefix. See sync --help.")
		return 2
	}
	prefix += "/"
	if *endpoint != "" {
		u, err := url.Parse(*endpoint)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(*endpoint, "#") {
			fmt.Fprintln(stderr, "--endpoint must be an HTTP or HTTPS URL without credentials, query, or fragment")
			return 2
		}
	}

	source := *sourceFlag
	if source == "" {
		var err error
		source, err = desktopPath()
		if err != nil {
			fmt.Fprintln(stderr, "Locate desktop:", err)
			return 1
		}
	}
	info, err := os.Stat(source)
	if err != nil {
		fmt.Fprintln(stderr, "Read source directory:", err)
		return 1
	}
	if !info.IsDir() {
		fmt.Fprintln(stderr, "The source must be a directory")
		return 2
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		fmt.Fprintln(stderr, "Open source directory:", err)
		return 1
	}
	defer root.Close()

	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(*region))
	if err != nil {
		fmt.Fprintln(stderr, "Load AWS configuration:", err)
		return 1
	}
	if cfg.Region == "" {
		fmt.Fprintln(stderr, "Set --region or configure AWS_REGION")
		return 2
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if *endpoint != "" {
			o.BaseEndpoint = endpoint
		}
		o.UsePathStyle = *pathStyle
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	counts, err := syncFiles(ctx, client, root, *bucket, prefix, stderr)
	fmt.Fprintf(stdout, "Uploaded: %d | Unchanged: %d | Skipped: %d | Failed: %d\n", counts.uploaded, counts.unchanged, counts.skipped, counts.failed)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if counts.failed != 0 {
		return 1
	}
	return 0
}
