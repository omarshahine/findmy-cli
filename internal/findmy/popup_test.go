package findmy

import (
	"image"
	"image/color"
	"os"
	"testing"
)

func TestFindDetailButtonRejectsMissingAndAmbiguousIcons(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 500, 100))
	lines := []TextLine{{Text: "Keys", X: 10, Y: 20, Width: 100, Height: 30}}
	if _, _, ok := FindDetailButton(img, lines, "Keys", 500); ok {
		t.Fatal("flat image has no button")
	}
	drawIcon := func(cx int) {
		for _, x := range []int{cx - 8, cx, cx + 8} {
			for y := 20; y < 50; y++ {
				for px := x - 3; px <= x+3; px++ {
					if (px-x)*(px-x)+(y-35)*(y-35) <= 4 {
						img.SetGray(px, y, color.Gray{Y: 255})
					}
				}
			}
		}
	}
	drawIcon(200)
	if _, _, ok := FindDetailButton(img, lines, "Keys", 500); !ok {
		t.Fatal("expected single icon")
	}
	drawIcon(400)
	if _, _, ok := FindDetailButton(img, lines, "Keys", 500); ok {
		t.Fatal("two possible icons must not produce a click")
	}
}

func TestPopupOpenedRequiresChangedHeading(t *testing.T) {
	before := []TextLine{{Text: "Keys", X: 100, Y: 100, Height: 24}}
	if PopupOpened(before, before, "Keys") {
		t.Fatal("no-op click was accepted")
	}
	after := []TextLine{{Text: "Keys", X: 40, Y: 40, Height: 50}}
	if !PopupOpened(before, after, "Keys") {
		t.Fatal("new sheet heading was rejected")
	}
	if PopupOpened(before, after, "Phone") {
		t.Fatal("wrong sheet was accepted")
	}
}

func TestExtractPopupAddressStopsAtStatusAndControls(t *testing.T) {
	for _, status := range []string{"No location found", "Offline", "Now", "Play Sound", "5 mi away", "5 min. ago", "2 hours ago", "5 mi"} {
		lines := []TextLine{
			{Text: "Keys", X: 40, Y: 40, Height: 50},
			{Text: status, X: 40, Y: 100, Height: 24},
			{Text: "100 Random Road", X: 40, Y: 150, Height: 24},
		}
		if got := ExtractPopupAddress(lines, "Keys"); got != "" {
			t.Errorf("%s: got %q", status, got)
		}
	}
}

func TestFindDetailButtonIssue29(t *testing.T) {
	f, err := os.Open("testdata/macos27-item-header.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	lines := []TextLine{{Text: "Wallet Power Bank", X: 29, Y: 35, Width: 480, Height: 45}}
	x, y, ok := FindDetailButton(img, lines, "Wallet Power Bank", img.Bounds().Dx())
	if !ok || abs(x-1290) > 8 || abs(y-56) > 8 {
		t.Fatalf("button = (%d,%d,%v), want (1290,56,true)", x, y, ok)
	}
	if _, _, ok := FindDetailButton(img, lines, "Other Item", img.Bounds().Dx()); ok {
		t.Fatal("matched wrong entity")
	}
	// The report is a cropped/enlarged sidebar, not a full-window capture.
	// Restore its crop offset and scale the original 1641px sidebar to the
	// production 340pt * 2 boundary. Never widen the search into the map.
	boundary := int(SidebarRightPt * 2)
	scale := float64(boundary) / 1641
	full := image.NewGray(image.Rect(0, 0, boundary, int(640*scale)))
	for y := 0; y < int(float64(img.Bounds().Dy())*scale); y++ {
		for x := 0; x < int(float64(img.Bounds().Dx())*scale); x++ {
			full.SetGray(x+int(240*scale), y+int(85*scale), color.Gray{Y: uint8(brightness(img, int(float64(x)/scale), int(float64(y)/scale)))})
		}
	}
	line := TextLine{Text: "Wallet Power Bank", X: int(269 * scale), Y: int(120 * scale), Width: int(480 * scale), Height: int(45 * scale)}
	x, y, ok = FindDetailButton(full, []TextLine{line}, "Wallet Power Bank", boundary)
	if !ok || abs(x-int(1530*scale)) > 5 || abs(y-int(141*scale)) > 5 {
		t.Fatalf("production boundary %d: (%d,%d,%v)", boundary, x, y, ok)
	}
	// Exercise the same source at different backing scales and in dark mode.
	for _, scale := range []float64{0.5, 1, 2} {
		for _, invert := range []bool{false, true} {
			w, h := int(float64(img.Bounds().Dx())*scale), int(float64(img.Bounds().Dy())*scale)
			variant := image.NewGray(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					v := brightness(img, int(float64(x)/scale), int(float64(y)/scale))
					if invert {
						v = 255 - v
					}
					variant.SetGray(x, y, color.Gray{Y: uint8(v)})
				}
			}
			line := lines[0]
			line.X, line.Y = int(float64(line.X)*scale), int(float64(line.Y)*scale)
			line.Width, line.Height = int(float64(line.Width)*scale), int(float64(line.Height)*scale)
			x, y, ok := FindDetailButton(variant, []TextLine{line}, "Wallet Power Bank", w)
			if !ok || abs(x-int(1290*scale)) > int(10*scale) || abs(y-int(56*scale)) > int(10*scale) {
				t.Errorf("scale %v inverted %v: (%d,%d,%v)", scale, invert, x, y, ok)
			}
		}
	}
}

func TestExtractPopupAddressIssue29(t *testing.T) {
	lines := []TextLine{
		{Text: "Wallet Power Bank", X: 133, Y: 120, Width: 240, Height: 24},
		{Text: "Random Road, Plymouth", X: 133, Y: 170, Width: 300, Height: 24},
		{Text: "Wallet Power Bank", X: 80, Y: 68, Width: 710, Height: 82},
		{Text: "100 Random Road, Plymouth, PL9 9XX, England", X: 79, Y: 194, Width: 730, Height: 33},
		{Text: "Now", X: 79, Y: 244, Width: 70, Height: 30},
		{Text: "Play Sound", X: 111, Y: 441, Width: 175, Height: 33},
	}
	got := ExtractPopupAddress(lines, "Wallet Power Bank")
	if got != "100 Random Road, Plymouth, PL9 9XX, England" {
		t.Fatalf("address = %q", got)
	}
	if got := ExtractPopupAddress(lines, "Other Item"); got != "" {
		t.Fatalf("wrong entity: %q", got)
	}
}
