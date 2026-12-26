// Package fsutil: sicheres Lesen und Schreiben von Dateien.
package fsutil

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WriteFileSync schreibt atomar und stromausfallsicher (Rechte 0600): temporäre
// Datei, fsync, rename, fsync des Ordners. Sonst kann nach einem Stromausfall
// eine leere Datei übrig bleiben.
func WriteFileSync(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// ReadJSON liest eine JSON-Datei nach v.
func ReadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// WriteJSON legt den Ordner an (0700) und schreibt v mit WriteFileSync.
func WriteJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteFileSync(path, b)
}
