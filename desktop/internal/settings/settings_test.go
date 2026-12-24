package settings

import (
	"path/filepath"
	"testing"
)

func TestParseKeepsKnownKeysInRange(t *testing.T) {
	got := Parse([]byte(`{"enabled": false, "loops": 2.3, "zoom": 9, "radius": 12, "stripWidth": 9000, "stripHeight": 1, "shortcut": "Shift+Z", "extra": "ignored"}`))
	want := Settings{Enabled: false, Loops: 2.5, Zoom: ZoomMax, Radius: RadiusMin, Strip: true, StripWidth: StripWidthMax, StripHeight: StripHeightMin, Gap: 1.5, ZoomOutWhenFast: false, ConvexRim: true, Shortcut: "Shift twice", MouseButton: 5, Sharpness: "soft",
		ZoomInKeys: "Ctrl+=", ZoomOutKeys: "Ctrl+-"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseFallsBackToDefaults(t *testing.T) {
	for _, input := range []string{``, `not json`, `[]`, `{"loops": "two", "zoom": null}`} {
		if got := Parse([]byte(input)); got != Defaults {
			t.Errorf("%q gave %+v", input, got)
		}
	}
}

func TestSaveThenLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	want := Settings{Enabled: true, Loops: 1.5, Zoom: 2.5, Radius: 200, Strip: false, StripWidth: 900, StripHeight: 240, Gap: 2, ZoomOutWhenFast: true, ConvexRim: false, Shortcut: "Ctrl+Alt+Z", MouseButton: 4, Sharpness: "strong", AutoUpdate: false, LastUpdateCheck: 1760184000,
		ZoomInKeys: "Ctrl+Up", ZoomOutKeys: "Ctrl+Down", CloseKey: "Esc", OnOffKey: "Ctrl+Alt+O"}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	if got := Load(path); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestUpdatesAreOffUnlessTurnedOn(t *testing.T) {
	if Parse([]byte(`{"zoom": 2}`)).AutoUpdate {
		t.Error("this fork must not replace itself with the original by default")
	}
	if !Parse([]byte(`{"autoUpdate": true, "strip": false}`)).AutoUpdate {
		t.Error("turning updates on did not stick")
	}
	if Parse([]byte(`{"autoUpdate": true}`)).AutoUpdate {
		t.Error("the original's own default, in the file both apps share, turned updates on")
	}
	if got := Parse([]byte(`{"lastUpdateCheck": -5}`)).LastUpdateCheck; got != 0 {
		t.Errorf("a negative check time was kept: %d", got)
	}
}

func TestKeysWhileOpenAreCleaned(t *testing.T) {
	got := Parse([]byte(`{"zoomInKeys": "Shift twice", "zoomOutKeys": "A", "closeKey": "Ctrl+W"}`))
	if got.ZoomInKeys != "Ctrl+=" || got.ZoomOutKeys != "Ctrl+-" || got.CloseKey != "Ctrl+W" {
		t.Errorf("got zoom in %q, zoom out %q, close %q", got.ZoomInKeys, got.ZoomOutKeys, got.CloseKey)
	}
	if got := Parse([]byte(`{"closeKey": ""}`)).CloseKey; got != "" {
		t.Errorf("no close key became %q", got)
	}
	if got := Parse([]byte(`{}`)); got.ZoomInKeys != "Ctrl+=" || got.CloseKey != "" {
		t.Errorf("a settings file from before these keys got %q and %q", got.ZoomInKeys, got.CloseKey)
	}
}

func TestOnOffKeyIsACombinationOrNone(t *testing.T) {
	if got := Parse([]byte(`{}`)).OnOffKey; got != "" {
		t.Errorf("the default on/off key is %q, want none", got)
	}
	for saved, want := range map[string]string{"ctrl+alt+o": "Ctrl+Alt+O", "Shift twice": "", "O": "", "": ""} {
		if got := Parse([]byte(`{"onOffKey": "` + saved + `"}`)).OnOffKey; got != want {
			t.Errorf("%q gave %q, want %q", saved, got, want)
		}
	}
}

func TestMouseButtonIsASideButtonOrNone(t *testing.T) {
	for saved, want := range map[string]int{`{}`: 5, `{"mouseButton": 0}`: 0, `{"mouseButton": 4}`: 4, `{"mouseButton": 5}`: 5, `{"mouseButton": 1}`: 5, `{"mouseButton": 4.5}`: 5} {
		if got := Parse([]byte(saved)).MouseButton; got != want {
			t.Errorf("%s gave %d, want %d", saved, got, want)
		}
	}
}

func TestSharpnessIsOneOfThree(t *testing.T) {
	for saved, want := range map[string]string{`{}`: "soft", `{"sharpness": "off"}`: "off", `{"sharpness": "soft"}`: "soft", `{"sharpness": "strong"}`: "strong", `{"sharpness": "max"}`: "soft", `{"sharpness": ""}`: "soft"} {
		if got := Parse([]byte(saved)).Sharpness; got != want {
			t.Errorf("%s gave %q, want %q", saved, got, want)
		}
	}
}
