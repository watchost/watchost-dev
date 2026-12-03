package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func loadDesktopSettings() (string, syncOptions, error) {
	var opts syncOptions
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", opts, err
	}
	path := filepath.Join(dir, "watchost", "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return path, opts, err
	}
	if err := json.Unmarshal(data, &opts); err != nil {
		return path, syncOptions{}, err
	}
	return path, opts, nil
}

func saveDesktopSettings(path string, opts syncOptions) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(opts)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}
