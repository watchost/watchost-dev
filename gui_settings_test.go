package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopSettingsOmitCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watchost", "settings.json")
	settings := syncOptions{Bucket: "old-bucket"}
	if err := saveDesktopSettings(path, settings); err != nil {
		t.Fatal(err)
	}
	settings = syncOptions{Bucket: "backups", Prefix: "desktop/pc", Profile: "test", PathStyle: true, AccessKeyID: "key-id", SecretAccessKey: "secret-key"}
	if err := saveDesktopSettings(path, settings); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored syncOptions
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	settings.AccessKeyID, settings.SecretAccessKey = "", ""
	if stored != settings {
		t.Error("saved settings differ from the non-secret configuration")
	}
	if bytes.Contains(data, []byte("key-id")) || bytes.Contains(data, []byte("secret-key")) {
		t.Error("saved settings contain credentials")
	}
}
