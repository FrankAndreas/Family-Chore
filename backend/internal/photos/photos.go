// Package photos keeps the task photos: an uploaded picture in, a WebP of at most 1280 px in the uploads folder out (the
// name and the format are Python's), and the way back from a file name in an address to a file in that folder.
//
// Nothing here uses the database, so nobody waits for its connection while a picture is decoded.
package photos

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/frankandreas/family-hub/go/pictures"
)

// MaxBytes is the largest upload taken: 10 MB, as Python's MAX_UPLOAD_SIZE.
const MaxBytes = 10 * 1024 * 1024

// ErrUnreadable is a picture that is none of the formats accepted, or not whole.
var ErrUnreadable = pictures.ErrUnreadable

// Serving a file: ErrInvalid is a name that points outside the folder (400), ErrNotFound a file that isn't there (404).
var (
	ErrInvalid  = errors.New("invalid filename")
	ErrNotFound = errors.New("file not found")
)

// options: Python (Pillow) took what it could open and stored WebP, quality 82, at most 1280 x 1280. libvips opens the
// formats a phone makes: JPEG, PNG, WebP, GIF and HEIC (iPhone), and only up to 64 MP (a small file can unpack into a
// giant one). The thumbnail the module also makes is not kept.
var options = pictures.Options{
	Formats:   []pictures.Format{pictures.JPEG, pictures.PNG, pictures.WebP, pictures.GIF, pictures.HEIC},
	MaxPixels: 64_000_000,
	Edge:      1280, ThumbEdge: 64,
	Output:  pictures.OutputWebP,
	Quality: 82, ThumbQuality: 50,
}

// Convert is the picture as stored: upright, at most 1280 px on the long side, WebP, without metadata. What is not a
// whole picture of the formats is ErrUnreadable. It waits its turn (one picture is decoded at a time) and leaves with
// ctx's error when ctx ends.
func Convert(ctx context.Context, data []byte) ([]byte, error) {
	p, err := pictures.Process(ctx, data, options)
	if err != nil {
		if errors.Is(err, pictures.ErrUnreadable) {
			return nil, ErrUnreadable
		}
		return nil, fmt.Errorf("photos: %w", err)
	}
	return p.Content, nil
}

// Save writes the photo into dir (made if it isn't there) as <32 hex digits>.webp and returns the name. The data goes
// under another name first, so a request at the same moment never gets half a file, and is on the disk itself when
// Save returns: the row that names it is written after, and a power cut must not leave a row whose file is missing.
func Save(dir string, data []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("photos: %w", err)
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("photos: %w", err)
	}
	name := hex.EncodeToString(id[:]) + ".webp"
	path := filepath.Join(dir, name)
	partial := path + ".part"
	err := writeSynced(partial, data)
	if err == nil {
		err = os.Rename(partial, path)
	}
	if err == nil {
		err = syncFolder(dir)
	}
	if err != nil {
		return "", errors.Join(fmt.Errorf("photos: %w", err), remove(partial), remove(path))
	}
	return name, nil
}

// RemoveLeftovers deletes the *.part files a crash during Save's rename left in dir (top level only). A folder that
// isn't there is fine. Call it at start, before any request can be saving a photo.
func RemoveLeftovers(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("photos: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".part") {
			errs = append(errs, remove(filepath.Join(dir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

// Remove deletes a photo saved by Save; one that is gone is fine.
func Remove(dir, name string) error { return remove(filepath.Join(dir, name)) }

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func writeSynced(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func syncFolder(path string) error {
	folder, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(folder.Sync(), folder.Close())
}

// Path is the file of the name in dir, for serving. As Python's check: where the name leads (symlinks followed) must be
// inside dir, else ErrInvalid; a file that isn't there is ErrNotFound. A name with a slash never reached Python's route
// (an encoded one is decoded before the router sees it), so it is not found; a folder is not served.
func Path(dir, name string) (string, error) {
	if name == "." || name == ".." {
		return "", ErrInvalid
	}
	if name == "" || strings.ContainsAny(name, "/\x00") {
		return "", ErrNotFound
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", ErrNotFound
	}
	path, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return "", ErrNotFound
	}
	if !strings.HasPrefix(path, root+string(filepath.Separator)) {
		return "", ErrInvalid
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return "", ErrNotFound
	}
	return path, nil
}
