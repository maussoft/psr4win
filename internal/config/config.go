// Package config keeps the settings of psr4win in
// %APPDATA%\psr4win\settings.json.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// What a screenshot shows.
const (
	AreaScreen = "screen" // the screen with the pointer
	AreaAll    = "all"    // all screens
	AreaWindow = "window" // the window that is clicked or typed in
)

// The file formats of the screenshots and of the recording.
const (
	FormatPNG  = "png"
	FormatJPEG = "jpeg"
	TypeHTML   = "html"
	TypeRTF    = "rtf"
)

// Settings is everything that is remembered between runs.
type Settings struct {
	Area   string `json:"area"`
	Format string `json:"format"`
	Typed  bool   `json:"typed"` // what is typed is recorded, unless it is a password

	OpenSaved bool   `json:"openSaved"` // open the file after saving it
	SaveDir   string `json:"saveDir"`   // the folder of the last file
	SaveType  string `json:"saveType"`  // and its type

	// The window, in pixels; a width of 0 lets Windows choose.
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximized bool `json:"maximized"`

	// Where the small window was while recording, when BarPlaced is set.
	BarX      int  `json:"barX"`
	BarY      int  `json:"barY"`
	BarPlaced bool `json:"barPlaced"`
}

// Default returns the settings of a first run.
func Default() *Settings {
	return &Settings{Area: AreaScreen, Format: FormatPNG, Typed: true, OpenSaved: true, SaveType: TypeHTML}
}

// Dir returns the folder of the settings file.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "psr4win"), nil
}

// Load reads the settings; without a readable file it returns the defaults.
func Load(dir string) *Settings {
	s := Default()
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return s
	}
	if json.Unmarshal(data, s) != nil {
		return Default()
	}
	s.Check()
	return s
}

// Check replaces values that make no sense by the defaults.
func (s *Settings) Check() {
	d := Default()
	if s.Area != AreaScreen && s.Area != AreaAll && s.Area != AreaWindow {
		s.Area = d.Area
	}
	if s.Format != FormatPNG && s.Format != FormatJPEG {
		s.Format = d.Format
	}
	if s.SaveType != TypeHTML && s.SaveType != TypeRTF {
		s.SaveType = d.SaveType
	}
}

// Save writes the settings.
func (s *Settings) Save(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "settings.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "settings.json"))
}
