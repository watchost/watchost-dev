package s3sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const hashMetadata = "desktop-sync-sha256"

// Counts summarizes the outcome of a sync.
type Counts struct {
	Uploaded, Unchanged, Skipped, Failed int
}

type cancellableReader struct {
	ctx context.Context
	io.Reader
}

func (reader cancellableReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.Reader.Read(buffer)
}

func syncFiles(ctx context.Context, client *s3.Client, root *os.Root, bucket, prefix string, log io.Writer) (Counts, error) {
	var counts Counts
	remote, err := listRemote(ctx, client, bucket, prefix)
	if err != nil {
		return counts, fmt.Errorf("list objects: %w", err)
	}
	uploader := transfermanager.New(client, func(o *transfermanager.Options) {
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	err = fs.WalkDir(root.FS(), ".", func(relative string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			counts.Failed++
			fmt.Fprintf(log, "%q: %v\n", relative, walkErr)
			return nil
		}
		if relative == "." {
			return nil
		}

		path := filepath.FromSlash(relative)
		skip, err := skipSource(root, path, entry)
		if err != nil {
			counts.Failed++
			fmt.Fprintf(log, "%q: %v\n", relative, err)
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if skip {
			counts.Skipped++
			fmt.Fprintf(log, "Skipped %q\n", relative)
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		key := prefix + relative
		remoteSize, exists := remote[key]
		uploaded, err := syncFile(ctx, client, uploader, root, path, bucket, key, remoteSize, exists)
		switch {
		case err != nil:
			counts.Failed++
			fmt.Fprintf(log, "%q: %v\n", relative, err)
		case uploaded:
			counts.Uploaded++
		default:
			counts.Unchanged++
		}
		return ctx.Err()
	})
	return counts, err
}

func listRemote(ctx context.Context, client *s3.Client, bucket, prefix string) (map[string]int64, error) {
	remote := make(map[string]int64)
	pages := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{
		Bucket: aws.String(bucket), Prefix: aws.String(prefix), EncodingType: types.EncodingTypeUrl,
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, object := range page.Contents {
			key := aws.ToString(object.Key)
			if page.EncodingType == types.EncodingTypeUrl {
				key, err = url.PathUnescape(key)
				if err != nil {
					return nil, fmt.Errorf("decode S3 object key: %w", err)
				}
			}
			if strings.HasPrefix(key, prefix) && object.Size != nil {
				remote[key] = *object.Size
			}
		}
	}
	return remote, nil
}

func syncFile(ctx context.Context, client *s3.Client, uploader *transfermanager.Client, root *os.Root, path, bucket, key string, remoteSize int64, exists bool) (bool, error) {
	if len(key) > 1024 || !utf8.ValidString(key) {
		return false, errors.New("S3 key must be valid UTF-8 and at most 1024 bytes")
	}
	file, err := openSource(root, path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	digest := sha256.New()
	size, err := io.Copy(digest, cancellableReader{ctx, file})
	if err != nil {
		return false, fmt.Errorf("read file: %w", err)
	}
	if size != info.Size() {
		return false, errors.New("the file size changed while reading")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	checksum := hex.EncodeToString(digest.Sum(nil))
	if exists && remoteSize == size {
		object, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			return false, fmt.Errorf("read object metadata: %w", err)
		}
		if object.ContentLength != nil && *object.ContentLength == size && object.Metadata[hashMetadata] == checksum {
			return false, nil
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	_, err = uploader.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Body: file,
		Metadata: map[string]string{hashMetadata: checksum},
	})
	if err != nil {
		return false, fmt.Errorf("upload object: %w", err)
	}
	return true, nil
}
