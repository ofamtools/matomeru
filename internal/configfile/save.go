// Package configfile writes the user's JSON configuration files the one way
// every writer shares: indented JSON, an atomic temp-file rename, and a dated
// copy of the file as it was before the first write of each day.
//
// configfile imports only the standard library.
package configfile

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// BackupPath is the dated copy Save keeps of path: path.bak-YYYY-MM-DD.
func BackupPath(path string, now time.Time) string {
	return path + ".bak-" + now.Format("2006-01-02")
}

// Save copies the file at path to BackupPath (once a day: the first copy of
// the day is kept) and then writes v to path as indented JSON through a temp
// file and a rename, so a reader never sees half a file. A file that exists
// keeps its mode; a new one gets perm. It returns the backup's path, or ""
// when there was no file to copy. Comments of a JSONC file are not kept in
// the new file; the backup keeps them.
func Save(path string, v any, perm os.FileMode, now time.Time) (string, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	backup := ""
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
		backup = BackupPath(path, now)
		if err := copyIfAbsent(path, backup); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return backup, WriteAtomic(path, append(raw, '\n'), perm)
}

// WriteAtomic writes b to path through a temp file in the same directory and
// a rename, creating the directory when needed.
func WriteAtomic(path string, b []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) //nolint:errcheck // gone after the rename
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func copyIfAbsent(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read only
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
