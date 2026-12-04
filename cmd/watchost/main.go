package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/watchost/watchost-dev/internal/s3sync"
)

//go:generate go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -manifest watchost.manifest -o watchost_windows_amd64.syso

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
	var opts s3sync.Options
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
	counts, code, err := s3sync.Run(ctx, opts, stderr)
	if counts != nil {
		fmt.Fprintf(stdout, "Uploaded: %d | Unchanged: %d | Skipped: %d | Failed: %d\n", counts.Uploaded, counts.Unchanged, counts.Skipped, counts.Failed)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
	}
	return code
}
