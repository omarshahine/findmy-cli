package findmy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRingFramesRemainForInvocationCleanup(t *testing.T) {
	dir := t.TempDir()
	capture := func(_ *Window, shot string) error {
		return os.WriteFile(shot, []byte("synthetic capture"), 0600)
	}
	ocr := func(shot string) ([]TextLine, error) {
		if _, err := os.Stat(shot); err != nil {
			return nil, err
		}
		return []TextLine{{Text: "Play Sound"}}, nil
	}
	for _, name := range []string{"snap.png", "scroll-find.png", "ring-scale.png"} {
		shot := filepath.Join(dir, name)
		if _, err := readRingFrame(&Window{}, shot, capture, ocr); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(shot); err != nil {
			t.Fatalf("capture removed before invocation cleanup: %v", err)
		}
	}
	if got := pollOCRWith(&Window{}, dir, time.Second, time.Millisecond, func([]TextLine) bool { return true }, capture, ocr); got == nil {
		t.Fatal("poll did not match")
	}
	if _, err := os.Stat(filepath.Join(dir, "poll.png")); err != nil {
		t.Fatalf("poll capture removed: %v", err)
	}
}

func TestFindPlaySoundButtonMatchesLocalizedLabels(t *testing.T) {
	for _, label := range []string{"Play Sound", "Émettre un son", "Ton abspielen", "サウンドを再生"} {
		lines := []TextLine{
			{Text: "Omar's iPhone"},
			{Text: label, X: 100, Y: 400, Width: 80},
		}
		got := findPlaySoundButton(lines)
		if got == nil {
			t.Fatalf("label %q not matched", label)
		}
		if got.Text != label {
			t.Fatalf("matched %q, want %q", got.Text, label)
		}
	}
}

func TestFindPlaySoundButtonIgnoresUnrelatedText(t *testing.T) {
	lines := []TextLine{{Text: "Directions"}, {Text: "Notify When Found"}, {Text: ""}}
	if got := findPlaySoundButton(lines); got != nil {
		t.Fatalf("matched %q, want no match", got.Text)
	}
}

// The button label is OCR'd, so it arrives with whatever case and padding the
// renderer produced.
func TestFindPlaySoundButtonToleratesCaseAndPadding(t *testing.T) {
	lines := []TextLine{{Text: "  PLAY SOUND  "}}
	if findPlaySoundButton(lines) == nil {
		t.Fatal("uppercase padded label not matched")
	}
}

func TestImageScaleForFallsBackWhenImageMissing(t *testing.T) {
	w := &Window{Width: 1024}
	if got := imageScaleFor(w, filepath.Join(t.TempDir(), "nope.png")); got != 2.0 {
		t.Fatalf("got %v, want 2.0", got)
	}
}

func TestAliasesRoundTripAndResolveCaseInsensitively(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	if got := LoadAliases(); len(got) != 0 {
		t.Fatalf("expected no aliases in a fresh home, got %v", got)
	}
	if got := ResolveAlias("phone"); got != "phone" {
		t.Fatalf("unknown alias should pass through, got %q", got)
	}

	if err := SaveAliases(map[string]string{"Phone": "Omar's iPhone"}); err != nil {
		t.Fatal(err)
	}
	if got := ResolveAlias("PHONE"); got != "Omar's iPhone" {
		t.Fatalf("got %q, want the mapped device", got)
	}
	if got := ResolveAlias("  phone  "); got != "Omar's iPhone" {
		t.Fatalf("padded input got %q", got)
	}

	data, err := os.ReadFile(filepath.Join(home, ".config", "findmy-cli", "aliases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("aliases file is not valid JSON: %v", err)
	}
	if m["Phone"] != "Omar's iPhone" {
		t.Fatalf("on disk: %v", m)
	}
}

// A corrupt file must not take the CLI down; every command resolves aliases.
func TestLoadAliasesSurvivesCorruptFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "findmy-cli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aliases.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadAliases(); len(got) != 0 {
		t.Fatalf("got %v, want an empty map", got)
	}
}

func TestMatchSidebarDevicePrefersExactOverSubstring(t *testing.T) {
	// "Omar's iPhone 15" sits above the exact match; the exact one must win.
	lines := []TextLine{
		{Text: "Omar's iPhone 15", X: 60, Y: 100, Width: 200},
		{Text: "Omar's iPhone", X: 60, Y: 200, Width: 180},
	}
	got := matchSidebarDevice(lines, "Omar's iPhone", 680)
	if got == nil || got.Name != "Omar's iPhone" || got.NameY != 200 {
		t.Fatalf("got %+v, want the exact row at y=200", got)
	}
}

func TestMatchSidebarDeviceFallsBackToSubstring(t *testing.T) {
	lines := []TextLine{{Text: "Omar's iPhone 15", X: 60, Y: 100, Width: 200}}
	got := matchSidebarDevice(lines, "iphone", 680)
	if got == nil || got.Name != "Omar's iPhone 15" {
		t.Fatalf("got %+v, want the substring row", got)
	}
}

func TestMatchSidebarDeviceIgnoresDetailPane(t *testing.T) {
	// Same name, but rendered in the card to the right of the sidebar.
	lines := []TextLine{{Text: "Omar's iPhone", X: 900, Y: 100, Width: 180}}
	if got := matchSidebarDevice(lines, "Omar's iPhone", 680); got != nil {
		t.Fatalf("got %+v, want no sidebar match", got)
	}
}

func TestMatchSidebarDeviceEmptyTargets(t *testing.T) {
	lines := []TextLine{{Text: "Omar's iPhone", X: 60, Width: 180}}
	if got := matchSidebarDevice(lines, "   ", 680); got != nil {
		t.Fatalf("got %+v, want nil for a blank target", got)
	}
}

func TestCardShowsDeviceRequiresTheCardNotTheSidebar(t *testing.T) {
	sidebarOnly := []TextLine{{Text: "Omar's iPhone", X: 60, Width: 180}}
	if cardShowsDevice(sidebarOnly, "Omar's iPhone", 680) {
		t.Fatal("a sidebar row must not count as the card being open")
	}

	cardOpen := []TextLine{
		{Text: "Omar's iPhone", X: 60, Width: 180},
		{Text: "Omar's iPhone", X: 900, Width: 180},
	}
	if !cardShowsDevice(cardOpen, "Omar's iPhone", 680) {
		t.Fatal("card text to the right of the sidebar should count")
	}
}

// The fast path exists to skip re-navigation. It must not fire when the open
// card belongs to a different device, or a ring lands on the wrong one.
func TestCardShowsDeviceRejectsAnotherDevicesCard(t *testing.T) {
	lines := []TextLine{{Text: "Sarah's iPad", X: 900, Width: 160}, {Text: "Play Sound", X: 950}}
	if cardShowsDevice(lines, "Omar's iPhone", 680) {
		t.Fatal("another device's open card must not satisfy the fast path")
	}
}

func TestCardRejectsPartialTitle(t *testing.T) {
	if cardShowsDevice([]TextLine{{Text: "Test Phone Pro", X: 900}}, "Test Phone", 680) {
		t.Fatal("partial title accepted")
	}
}

func TestScanDeviceFramesSearchesPastPartialAndReacquires(t *testing.T) {
	for _, exact := range []bool{true, false} {
		page, phase := 0, 0
		got, err := scanDeviceFrames("Test Phone", func() ([]TextLine, int, error) {
			defer func() { page++ }()
			if phase == 1 {
				return []TextLine{{Text: "Test Phone Pro", X: 20, Y: 900}}, 680, nil
			}
			if page == 0 {
				return []TextLine{{Text: "Test Phone Pro", X: 20, Y: 100}}, 680, nil
			}
			if exact && page == 5 {
				return []TextLine{{Text: "Test Phone", X: 20, Y: 500}}, 680, nil
			}
			return []TextLine{{Text: "Other Unit", X: 20, Y: min(page, 18) * 30}}, 680, nil
		}, func() error { phase++; page = 0; return nil }, func() error { return nil })
		if err != nil || got == nil {
			t.Fatalf("%+v %v", got, err)
		}
		if exact && got.Name != "Test Phone" {
			t.Fatal("early partial won")
		}
		if !exact && got.NameY != 900 {
			t.Fatal("fallback coordinates were not reacquired")
		}
	}
}

func TestScanBudgetCannotAuthorizePartialMatch(t *testing.T) {
	reads, advances, rewinds := 0, 0, 0
	got, err := scanDeviceFrames("Test Phone", func() ([]TextLine, int, error) {
		reads++
		if reads == 1 || rewinds > 0 {
			return []TextLine{{Text: "Test Phone Pro", X: 20, Y: 100}}, 680, nil
		}
		return []TextLine{{Text: "Other Unit", X: 20, Y: reads * 30}}, 680, nil
	}, func() error { rewinds++; return nil }, func() error { advances++; return nil })
	if got != nil || err == nil || !strings.Contains(err.Error(), "incomplete") || rewinds != 0 || reads != 20 || advances != 19 {
		t.Fatalf("incomplete scan authorized fallback: hit=%+v err=%v reads=%d advances=%d rewinds=%d", got, err, reads, advances, rewinds)
	}
}

func TestScanDeviceFramesStopsWhenSidebarSettles(t *testing.T) {
	for _, partial := range []bool{false, true} {
		reads, advances, rewinds := 0, 0, 0
		got, err := scanDeviceFrames("Test Phone", func() ([]TextLine, int, error) {
			reads++
			name := "Other Unit"
			if partial {
				name = "Test Phone Pro"
			}
			y := 100
			if rewinds > 0 {
				y = 700
			}
			return []TextLine{{Text: name, X: 20, Y: y}}, 680, nil
		}, func() error { rewinds++; return nil }, func() error { advances++; return nil })
		if advances != 1 {
			t.Fatalf("settled sidebar advanced %d times, want 1", advances)
		}
		if partial {
			if err != nil || got == nil || got.NameY != 700 || reads != 3 || rewinds != 1 {
				t.Fatalf("fallback not reacquired: hit=%+v err=%v reads=%d rewinds=%d", got, err, reads, rewinds)
			}
		} else if err == nil || got != nil || reads != 2 || rewinds != 0 {
			t.Fatalf("settled search: hit=%+v err=%v reads=%d rewinds=%d", got, err, reads, rewinds)
		}
	}
}
func TestVerifiedPlaySoundButton(t *testing.T) {
	for _, tc := range []struct {
		title string
		x, y  int
		ok    bool
	}{
		{"Test Phone", 950, 300, true}, {"Test Phone Pro", 950, 300, false},
		{"Test Phone", 50, 300, false}, {"Test Phone", 1900, 300, false}, {"Test Phone", 950, 50, false},
	} {
		lines := []TextLine{{Text: tc.title, X: 900, Y: 100, Width: 200}, {Text: "Play Sound", X: tc.x, Y: tc.y, Width: 100}}
		if got := verifiedPlaySoundButton(lines, "Test Phone", 680); (got != nil) != tc.ok {
			t.Fatalf("%+v: %+v", tc, got)
		}
	}
}

func TestMapLabelCannotVerifyAnotherCardsButton(t *testing.T) {
	lines := []TextLine{
		{Text: "Test Phone", X: 900, Y: 100, Width: 200, Height: 16},
		{Text: "Other Tablet", X: 900, Y: 150, Width: 200, Height: 24},
		{Text: "Play Sound", X: 950, Y: 300, Width: 100, Height: 16},
	}
	if verifiedPlaySoundButton(lines, "Test Phone", 680) != nil {
		t.Fatal("map label authorized another card")
	}
}

func TestScanSettlesDespiteOCRMetadataAndStatusChanges(t *testing.T) {
	reads, advances, rewinds := 0, 0, 0
	got, err := scanDeviceFrames("Test Phone", func() ([]TextLine, int, error) {
		reads++
		return []TextLine{
			{Text: "Test Phone Pro", X: 120 + reads%2, Y: 200 + reads%2, Width: 200 + reads, Height: 20, Confidence: float64(reads) / 30},
			{Text: "Home • " + strings.Repeat("now", reads), X: 120, Y: 230, Width: 180, Height: 18},
		}, 680, nil
	}, func() error { rewinds++; return nil }, func() error { advances++; return nil })
	if err != nil || got == nil || reads != 3 || advances != 1 || rewinds != 1 {
		t.Fatalf("stationary rows: %+v %v reads=%d advances=%d rewinds=%d", got, err, reads, advances, rewinds)
	}
}
