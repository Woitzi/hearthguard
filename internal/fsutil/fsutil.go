// Package fsutil: sicheres Lesen und Schreiben von Dateien.
package fsutil

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WriteFile legt fehlende Ordner an (0700 bzw. 0755 bei öffentlichen Dateien)
// und schreibt atomar und stromausfallsicher mit den Rechten mode: temporäre
// Datei, fsync, rename, fsync des Ordners. Sonst kann nach einem Stromausfall
// eine leere Datei übrig bleiben.
func WriteFile(path string, b []byte, mode os.FileMode) error {
	dirMode := os.FileMode(0o700)
	if mode&0o044 != 0 {
		dirMode = 0o755
	}
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	tmp := path + ".tmp"
	os.Remove(tmp) // Rest eines abgebrochenen Laufs (sonst gälten dessen Rechte)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if err := f.Chmod(mode); err != nil { // umask ausgleichen
		f.Close()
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

// WriteJSON schreibt v nur für den Besitzer lesbar (0600) mit WriteFile.
func WriteJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteFile(path, b, 0o600)
}
