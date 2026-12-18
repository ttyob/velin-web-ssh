package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImagePreviewETagTracksSizeAndModificationTime(t *testing.T) {
	file := filepath.Join(t.TempDir(), "preview.png")
	if err := os.WriteFile(file, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if imagePreviewETag(first) != imagePreviewETag(first) {
		t.Fatal("an unchanged file must keep a stable preview ETag")
	}

	modified := first.ModTime().Add(2 * time.Second)
	if err = os.Chtimes(file, modified, modified); err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if imagePreviewETag(first) == imagePreviewETag(second) {
		t.Fatal("same-size same-name overwrite with a new modification time must change the preview ETag")
	}

	if err = os.WriteFile(file, []byte("abcd"), 0o600); err != nil {
		t.Fatal(err)
	}
	third, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if imagePreviewETag(second) == imagePreviewETag(third) {
		t.Fatal("size changes must change the preview ETag")
	}
}
