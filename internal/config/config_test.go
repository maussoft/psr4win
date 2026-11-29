package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub")
	if got := Load(dir); *got != *Default() {
		t.Fatalf("without a file: %+v", got)
	}
	s := Default()
	s.Area, s.Format, s.Typed, s.OpenSaved, s.SaveType = AreaWindow, FormatJPEG, false, false, TypeRTF
	s.SaveDir, s.X, s.Width, s.Height, s.Maximized = `C:\Users\me\Documents`, 40, 800, 600, true
	s.BarX, s.BarY, s.BarPlaced = 500, 8, true
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	if got := Load(dir); *got != *s {
		t.Fatalf("got %+v, want %+v", got, s)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{broken"), 0o600)
	if got := Load(dir); *got != *Default() {
		t.Fatalf("with a broken file: %+v", got)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"width":640}`), 0o600)
	if got := Load(dir); got.Area != AreaScreen || !got.Typed || !got.OpenSaved || got.Width != 640 {
		t.Fatalf("with a partial file: %+v", got)
	}
	// Values that make no sense give way to the defaults.
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"area":"moon","format":"gif","saveType":"doc"}`), 0o600)
	if got, d := Load(dir), Default(); got.Area != d.Area || got.Format != d.Format || got.SaveType != d.SaveType {
		t.Fatalf("with a strange file: %+v", got)
	}
	// A web page was a type once: now it is a video.
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"saveType":"html"}`), 0o600)
	if got := Load(dir); got.SaveType != TypeMP4 {
		t.Fatalf("with a web page as the last type: %+v", got)
	}
	// A setting that is no more, of an older version, is left alone.
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"maxShots":25,"typed":false}`), 0o600)
	if got := Load(dir); got.Typed || got.Area != AreaScreen {
		t.Fatalf("with a file of an older version: %+v", got)
	}
}
