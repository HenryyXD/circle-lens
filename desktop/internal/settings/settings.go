// Package settings reads and writes the desktop app's settings file. The file is untrusted input: Load
// keeps only known keys with values in range (the same ranges as shared/lens-settings.js).
package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"

	"circlelens/internal/shortcut"
)

const (
	ZoomMin   = 1.2
	ZoomMax   = 4
	RadiusMin = 100
	RadiusMax = 300

	// The strip's size, in DIPs.
	StripWidthMin  = 400
	StripWidthMax  = 2400
	StripHeightMin = 120
	StripHeightMax = 800
)

// The choices for Settings.Sharpness.
const (
	SharpnessOff    = "off"
	SharpnessSoft   = "soft"
	SharpnessStrong = "strong"
)

// Settings are what the tray menu changes.
type Settings struct {
	// Enabled turns Circle Lens on: off, neither the circle gesture nor the shortcut opens the lens.
	Enabled bool `json:"enabled"`
	// Loops is the number of circles to draw (1-3, in halves).
	Loops float64 `json:"loops"`
	// Zoom is the zoom the lens opens at.
	Zoom float64 `json:"zoom"`
	// Radius is the glass radius in DIPs.
	Radius float64 `json:"radius"`
	// Strip makes the lens a wide rectangle, for reading along a line, instead of the circle (this fork only).
	Strip bool `json:"strip"`
	// StripWidth and StripHeight are the strip's size in DIPs.
	StripWidth  float64 `json:"stripWidth"`
	StripHeight float64 `json:"stripHeight"`
	// Gap is how long, in seconds, after the lens opens or closes before a circle counts again.
	Gap float64 `json:"gap"`
	// ZoomOutWhenFast eases the zoom out while the pointer moves fast, and back in as it slows.
	ZoomOutWhenFast bool `json:"zoomOutWhenFast"`
	// ConvexRim eases the zoom off in a thin band at the glass's rim, like a convex lens.
	ConvexRim bool `json:"convexRim"`
	// Shortcut opens and closes the lens: "Shift twice", "Ctrl+Alt+Z"... (see internal/shortcut).
	Shortcut string `json:"shortcut"`
	// ZoomInKeys and ZoomOutKeys step the zoom while the lens is open ("Ctrl+=", "Ctrl+-").
	ZoomInKeys  string `json:"zoomInKeys"`
	ZoomOutKeys string `json:"zoomOutKeys"`
	// CloseKey closes the lens while it is open ("Esc", "Ctrl+W"…), or "" for none.
	CloseKey string `json:"closeKey"`
	// OnOffKey turns Circle Lens on and off (Enabled) from anywhere: a key combination, or "" for none.
	OnOffKey string `json:"onOffKey"`
	// MouseButton is the mouse's side button that, held, zooms with the wheel and opens or closes the lens
	// with a left click: 4 (Back), 5 (Forward), or 0 for none (this fork only; Windows only).
	MouseButton int `json:"mouseButton"`
	// Sharpness is how much the enlarged picture is sharpened: SharpnessOff, SharpnessSoft or SharpnessStrong
	// (this fork only; Windows only).
	Sharpness string `json:"sharpness"`
	// DeclinedInstall is set when someone chose to just run it rather than install it.
	DeclinedInstall bool `json:"declinedInstall"`
	// Welcomed is set once the first-run notification has been shown.
	Welcomed bool `json:"welcomed"`
	// AutoUpdate lets the installed app check GitHub for a new release once a day and install it.
	// Off, it never checks on its own; "Check for updates" still works.
	AutoUpdate bool `json:"autoUpdate"`
	// LastUpdateCheck is when it last checked for an update (Unix seconds), so restarts don't check again.
	LastUpdateCheck int64 `json:"lastUpdateCheck"`
}

// Defaults match the browser extension and BoundStretch's reading lens, except for this fork's own: the
// lens opens as a strip, keeps its zoom when the pointer moves fast, listens to the mouse's side button,
// sharpens its picture a little, and doesn't update by itself (an update would be the original Circle Lens).
var Defaults = Settings{Enabled: true, Loops: 2, Zoom: 1.8, Radius: 150, Strip: true, StripWidth: 1400, StripHeight: 350, Gap: 1.5, ZoomOutWhenFast: false, ConvexRim: true, Shortcut: shortcut.Default, MouseButton: 5, Sharpness: SharpnessSoft, AutoUpdate: false,
	ZoomInKeys: shortcut.DefaultZoomIn, ZoomOutKeys: shortcut.DefaultZoomOut}

const (
	GapMin = 0.6
	GapMax = 5
)

// ClampZoom rounds to a tenth and keeps the zoom between ZoomMin and ZoomMax.
func ClampZoom(zoom float64) float64 {
	return math.Min(ZoomMax, math.Max(ZoomMin, math.Round(zoom*10)/10))
}

type raw struct {
	Enabled  *bool    `json:"enabled"`
	Loops    *float64 `json:"loops"`
	Zoom     *float64 `json:"zoom"`
	Radius   *float64 `json:"radius"`
	Strip    *bool    `json:"strip"`
	Width    *float64 `json:"stripWidth"`
	Height   *float64 `json:"stripHeight"`
	Gap      *float64 `json:"gap"`
	Fast     *bool    `json:"zoomOutWhenFast"`
	Shortcut *string  `json:"shortcut"`
	Rim      *bool    `json:"convexRim"`
	Welcomed *bool    `json:"welcomed"`
	Declined *bool    `json:"declinedInstall"`
	Update   *bool    `json:"autoUpdate"`
	ZoomIn   *string  `json:"zoomInKeys"`
	ZoomOut  *string  `json:"zoomOutKeys"`
	Close    *string  `json:"closeKey"`
	OnOff    *string  `json:"onOffKey"`
	Checked  *int64   `json:"lastUpdateCheck"`
	Mouse    *float64 `json:"mouseButton"`
	Sharp    *string  `json:"sharpness"`
}

func within(value *float64, low, high float64) (float64, bool) {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return 0, false
	}
	return math.Min(high, math.Max(low, *value)), true
}

// Clean turns decoded JSON into settings: anything missing or invalid falls back to the default.
func (r raw) clean() Settings {
	out := Defaults
	if r.Enabled != nil {
		out.Enabled = *r.Enabled
	}
	if loops, ok := within(r.Loops, 1, 3); ok {
		out.Loops = math.Round(loops*2) / 2
	}
	if zoom, ok := within(r.Zoom, ZoomMin, ZoomMax); ok {
		out.Zoom = ClampZoom(zoom)
	}
	if radius, ok := within(r.Radius, RadiusMin, RadiusMax); ok {
		out.Radius = math.Round(radius)
	}
	if r.Strip != nil {
		out.Strip = *r.Strip
	}
	if width, ok := within(r.Width, StripWidthMin, StripWidthMax); ok {
		out.StripWidth = math.Round(width)
	}
	if height, ok := within(r.Height, StripHeightMin, StripHeightMax); ok {
		out.StripHeight = math.Round(height)
	}
	if gap, ok := within(r.Gap, GapMin, GapMax); ok {
		out.Gap = math.Round(gap*10) / 10
	}
	if r.Fast != nil {
		out.ZoomOutWhenFast = *r.Fast
	}
	if r.Rim != nil {
		out.ConvexRim = *r.Rim
	}
	if r.Shortcut != nil {
		if parsed, err := shortcut.Parse(*r.Shortcut); err == nil {
			out.Shortcut = parsed.String()
		}
	}
	out.Welcomed = r.Welcomed != nil && *r.Welcomed
	out.DeclinedInstall = r.Declined != nil && *r.Declined
	// The original app shares this file and turns updates on by itself; here they would replace this fork
	// with it. Only a file this fork wrote (the original drops `strip`) says what was chosen here.
	if r.Update != nil && r.Strip != nil {
		out.AutoUpdate = *r.Update
	}
	whileOpen := func(saved *string, fallback string) string {
		if saved != nil {
			if parsed, err := shortcut.ParseWhileOpen(*saved); err == nil {
				return parsed.String()
			}
		}
		return fallback
	}
	out.ZoomInKeys = whileOpen(r.ZoomIn, shortcut.DefaultZoomIn)
	out.ZoomOutKeys = whileOpen(r.ZoomOut, shortcut.DefaultZoomOut)
	out.CloseKey = whileOpen(r.Close, "")
	if r.OnOff != nil {
		if parsed, err := shortcut.Parse(*r.OnOff); err == nil && !parsed.IsDoubleTap() {
			out.OnOffKey = parsed.String()
		}
	}
	if r.Mouse != nil && (*r.Mouse == 0 || *r.Mouse == 4 || *r.Mouse == 5) {
		out.MouseButton = int(*r.Mouse)
	}
	if r.Sharp != nil && (*r.Sharp == SharpnessOff || *r.Sharp == SharpnessSoft || *r.Sharp == SharpnessStrong) {
		out.Sharpness = *r.Sharp
	}
	if r.Checked != nil && *r.Checked > 0 {
		out.LastUpdateCheck = *r.Checked
	}
	return out
}

// Parse cleans settings from JSON bytes; bad JSON gives the defaults.
func Parse(data []byte) Settings {
	var decoded raw
	if json.Unmarshal(data, &decoded) != nil {
		return Defaults
	}
	return decoded.clean()
}

// Path is where the settings live: <user config>/<app>/settings.json, app being "CircleLens" (a test
// build passes its own name, so it never touches the settings in daily use).
func Path(app string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, app, "settings.json"), nil
}

// Load reads the settings file, or the defaults if there is none.
func Load(path string) Settings {
	data, err := os.ReadFile(path)
	if err != nil {
		return Defaults
	}
	return Parse(data)
}

// Save writes the settings (cleaned) through a temporary file, so a crash never leaves half a file.
func Save(path string, value Settings) error {
	enabled, welcomed, fast, rim, keys, declined := value.Enabled, value.Welcomed, value.ZoomOutWhenFast, value.ConvexRim, value.Shortcut, value.DeclinedInstall
	update, checked, strip := value.AutoUpdate, value.LastUpdateCheck, value.Strip
	zoomIn, zoomOut, closeKey, onOff := value.ZoomInKeys, value.ZoomOutKeys, value.CloseKey, value.OnOffKey
	mouse, sharp := float64(value.MouseButton), value.Sharpness
	cleaned := raw{Enabled: &enabled, Loops: &value.Loops, Zoom: &value.Zoom, Radius: &value.Radius, Strip: &strip, Width: &value.StripWidth, Height: &value.StripHeight, Gap: &value.Gap, Fast: &fast, Rim: &rim, Shortcut: &keys,
		Welcomed: &welcomed, Declined: &declined, Update: &update, Checked: &checked, ZoomIn: &zoomIn, ZoomOut: &zoomOut, Close: &closeKey, OnOff: &onOff, Mouse: &mouse, Sharp: &sharp}.clean()
	data, err := json.MarshalIndent(cleaned, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}
