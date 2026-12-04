package main

import (
	"bytes"
	"fmt"
	"github.com/watchost/watchost-dev/internal/s3sync"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestSyncCommand(t *testing.T) {
	source := t.TempDir()
	t.Setenv("AWS_ACCESS_KEY_ID", "test-access-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret-key")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(source, "missing-config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(source, "missing-credentials"))
	const hashMetadata = "desktop-sync-sha256"
	const prefix = "desktop/pc/"
	const name = "子目录/账单 + 10%.txt"
	const empty = "empty.txt"
	const deleted = "deleted.txt"
	var lock sync.Mutex
	type object struct{ body, hash string }
	objects := map[string]object{prefix + deleted: {body: "keep me"}}
	failUpload, failList, paged := false, false, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=test-access-key/") {
			t.Error("the S3 request was not signed with the test credentials")
		}
		key := strings.TrimPrefix(r.URL.Path, "/backups/")
		switch r.Method {
		case http.MethodGet:
			query := r.URL.Query()
			if query.Get("list-type") != "2" || query.Get("prefix") != prefix || query.Get("encoding-type") != "url" {
				t.Errorf("unexpected list query %q", r.URL.RawQuery)
			}
			if failList {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, "<ListBucketResult><EncodingType>url</EncodingType>")
			if query.Get("continuation-token") == "" {
				fmt.Fprint(w, "<IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken>")
				key := prefix + deleted
				fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size></Contents>", url.PathEscape(key), len(objects[key].body))
			} else {
				paged = true
				fmt.Fprint(w, "<IsTruncated>false</IsTruncated>")
				for key, obj := range objects {
					if key != prefix+deleted {
						fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size></Contents>", url.PathEscape(key), len(obj.body))
					}
				}
			}
			fmt.Fprint(w, "</ListBucketResult>")
		case http.MethodHead:
			obj, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(obj.body)))
			w.Header().Set("x-amz-meta-"+hashMetadata, obj.hash)
		case http.MethodPut:
			if failUpload && key == prefix+"a-fails.txt" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			objects[key] = object{string(body), r.Header.Get("x-amz-meta-" + hashMetadata)}
			w.Header().Set("ETag", `"test"`)
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	args := []string{"sync", "--source", source, "--bucket", "backups", "--prefix", "desktop/pc", "--endpoint", server.URL, "--path-style"}
	checkRun := func(code int, summary string) string {
		t.Helper()
		var output, logs bytes.Buffer
		if got := run(t.Context(), args, &output, &logs); got != code || !strings.Contains(output.String(), summary) {
			t.Fatalf("exit %d, stdout %q, stderr %q; want exit %d and %q", got, output.String(), logs.String(), code, summary)
		}
		return logs.String()
	}
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(name, "old")
	write(empty, "")
	checkRun(0, "Uploaded: 2 | Unchanged: 0 | Skipped: 0 | Failed: 0")
	checkRun(0, "Uploaded: 0 | Unchanged: 2 | Skipped: 0 | Failed: 0")
	path := filepath.Join(source, filepath.FromSlash(name))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	write(name, "new")
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(source, empty)); err != nil {
		t.Fatal(err)
	}
	write("a-fails.txt", "retry me")
	lock.Lock()
	failUpload = true
	lock.Unlock()
	if logs := checkRun(1, "Uploaded: 1 | Unchanged: 0 | Skipped: 0 | Failed: 1"); !strings.Contains(logs, "a-fails.txt") {
		t.Errorf("missing failed file name in %q", logs)
	}
	lock.Lock()
	failUpload = false
	lock.Unlock()
	checkRun(0, "Uploaded: 1 | Unchanged: 1 | Skipped: 0 | Failed: 0")
	lock.Lock()
	failList = true
	emptyObject, kept := objects[prefix+empty]
	if !paged || !kept || emptyObject.body != "" || emptyObject.hash == "" || objects[prefix+deleted].body != "keep me" || objects[prefix+name].body != "new" {
		t.Error("pagination, content, or remote retention did not match")
	}
	lock.Unlock()
	checkRun(1, "Uploaded: 0 | Unchanged: 0 | Skipped: 0 | Failed: 0")

	lock.Lock()
	failList = false
	lock.Unlock()
	t.Setenv("AWS_ACCESS_KEY_ID", "ignored-key")
	counts, code, err := s3sync.Run(t.Context(), s3sync.Options{
		Source: source, Bucket: "backups", Prefix: prefix, Endpoint: server.URL, PathStyle: true,
		AccessKeyID: "test-access-key", SecretAccessKey: "test-secret-key",
	}, io.Discard)
	if err != nil || code != 0 || counts == nil || counts.Unchanged != 2 {
		t.Fatalf("explicit credentials: counts = %+v, exit = %d, error = %v", counts, code, err)
	}
}
