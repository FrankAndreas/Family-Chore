package photos_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/frankandreas/family-hub/go/pictures"

	"github.com/frankandreas/family-chore/backend-go/internal/photos"
)

func TestMain(m *testing.M) {
	if err := pictures.Start(); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func canvas(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	return img
}

func jpegOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, canvas(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func isWebP(data []byte) bool {
	return len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

func TestConvertMakesAWebPOfEveryFormatAccepted(t *testing.T) {
	var p, g bytes.Buffer
	if err := png.Encode(&p, canvas(40, 30)); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&g, canvas(40, 30), nil); err != nil {
		t.Fatal(err)
	}
	heic, err := os.ReadFile("testdata/heic.heic")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"jpeg": jpegOf(t, 40, 30), "png": p.Bytes(), "gif": g.Bytes(), "heic": heic} {
		out, err := photos.Convert(t.Context(), data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !isWebP(out) {
			t.Fatalf("%s: the result is no WebP", name)
		}
	}
}

func TestConvertShrinksToAtMost1280Pixels(t *testing.T) {
	out, err := photos.Convert(t.Context(), jpegOf(t, 2000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	// The VP8 header of a lossy WebP holds the size: width and height are 14 bits each at bytes 26 and 28
	if len(out) < 30 || out[12] != 'V' || out[15] != ' ' {
		t.Skipf("not a plain lossy WebP (chunk %q)", out[12:16])
	}
	w, h := int(out[26])|int(out[27]&0x3f)<<8, int(out[28])|int(out[29]&0x3f)<<8
	if w != 1280 || h != 640 {
		t.Fatalf("size = %dx%d, want 1280x640", w, h)
	}
}

func TestConvertRefusesWhatIsNoPictureOfTheFormats(t *testing.T) {
	bmp := []byte{'B', 'M', 58, 0, 0, 0, 0, 0, 0, 0, 54, 0, 0, 0, 40, 0, 0, 0, 2, 0, 0, 0, 2, 0, 0, 0, 1, 0, 24, 0, 0, 0, 0, 0,
		4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 255, 0, 0}
	for name, data := range map[string][]byte{
		"bmp": bmp, "text": []byte("not a picture"), "empty": nil, "cut off": jpegOf(t, 40, 30)[:100], "jpeg start": {0xff, 0xd8, 0xff},
	} {
		if _, err := photos.Convert(t.Context(), data); !errors.Is(err, photos.ErrUnreadable) {
			t.Fatalf("%s: err = %v, want ErrUnreadable", name, err)
		}
	}
}

func TestSaveNamesTheFileLikePython(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uploads") // made when the first photo comes, as Python did
	name, err := photos.Save(dir, []byte("RIFFxxxxWEBPdata"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{32}\.webp$`).MatchString(name) {
		t.Fatalf("name = %q", name)
	}
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || string(got) != "RIFFxxxxWEBPdata" {
		t.Fatalf("file = %q, %v", got, err)
	}
	other, _ := photos.Save(dir, []byte("x"))
	if other == name {
		t.Fatal("two photos got one name")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(left) > 0 {
		t.Fatalf("partial files left: %v", left)
	}
}

func TestPathStaysInsideTheFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "uploads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "a.webp"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret"), 0o644)
	os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(dir, "link.webp"))
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)

	if p, err := photos.Path(dir, "a.webp"); err != nil || filepath.Base(p) != "a.webp" {
		t.Fatalf("a.webp: %q, %v", p, err)
	}
	for name, want := range map[string]error{
		"..": photos.ErrInvalid, ".": photos.ErrInvalid, "link.webp": photos.ErrInvalid, "gone.webp": photos.ErrNotFound,
		"a/b": photos.ErrNotFound, "..\x00": photos.ErrNotFound, "sub": photos.ErrNotFound, "../secret.txt": photos.ErrNotFound,
	} {
		if _, err := photos.Path(dir, name); !errors.Is(err, want) {
			t.Errorf("%q: err = %v, want %v", name, err, want)
		}
	}
}

func TestRemoveLeftoversDeletesOnlyPartFilesOnTheTopLevel(t *testing.T) {
	dir := t.TempDir()
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	part := filepath.Join(dir, "0123456789abcdef0123456789abcdef.webp.part")
	photo := filepath.Join(dir, "0123456789abcdef0123456789abcdef.webp")
	deeper := filepath.Join(dir, "sub", "x.webp.part")
	write(part)
	write(photo)
	write(deeper)
	if err := photos.RemoveLeftovers(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(part); err == nil {
		t.Error("the .part file is still there")
	}
	for _, kept := range []string{photo, deeper} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was removed: %v", kept, err)
		}
	}
	// A folder that is not there is fine
	if err := photos.RemoveLeftovers(filepath.Join(dir, "none")); err != nil {
		t.Errorf("missing folder: %v", err)
	}
}
