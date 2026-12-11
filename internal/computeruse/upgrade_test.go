package computeruse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func makeSolidPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type takeoverBackend struct {
	fakeBackend
	pngData    []byte
	elements   []UIElement
	ptrX, ptrY float64
	escDown    bool
}

func (b *takeoverBackend) Observe(_ context.Context, _ uint32) (Screen, []byte, error) {
	img := b.pngData
	if len(img) == 0 {
		img = []byte("png")
	}
	return Screen{
		Display:       Display{ID: 1, Width: 2000, Height: 1000, Primary: true},
		Width:         1000,
		Height:        500,
		DesktopWidth:  2000,
		DesktopHeight: 1000,
		FrontmostPID:  42,
		Application:   "Safari",
		Accessibility: true,
		Elements:      b.elements,
	}, img, nil
}

func (b *takeoverBackend) PointerState() (float64, float64, bool, error) {
	return b.ptrX, b.ptrY, b.escDown, nil
}

func (b *takeoverBackend) Execute(ctx context.Context, action string, r Request) (json.RawMessage, error) {
	if r.X != nil && r.Y != nil {
		b.ptrX, b.ptrY = float64(*r.X), float64(*r.Y)
	} else if r.ToX != nil && r.ToY != nil {
		b.ptrX, b.ptrY = float64(*r.ToX), float64(*r.ToY)
	}
	return b.fakeBackend.Execute(ctx, action, r)
}

func TestElementIDResolutionAndZoomMapping(t *testing.T) {
	rawPNG := makeSolidPNG(t, 1000, 500, color.RGBA{R: 30, G: 40, B: 50, A: 255})
	b := &takeoverBackend{
		pngData: rawPNG,
		elements: []UIElement{
			{ID: "e1", Role: "AXButton", Label: "Search", Enabled: true, X: 200, Y: 100, Width: 80, Height: 40},
			{ID: "e2", Role: "AXButton", Label: "Submit", Enabled: true, X: 400, Y: 200, Width: 100, Height: 50},
		},
	}
	c := New(b)

	// 1. Full observation with SoM JPEG encoding.
	out, err := c.Call(context.Background(), "u1", "observe", Request{})
	if err != nil {
		t.Fatal(err)
	}
	if out.MIMEType != "image/jpeg" {
		t.Fatalf("expected JPEG observation for VLM, got %q", out.MIMEType)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out.PNG)); err != nil {
		t.Fatalf("SoM observation is not valid JPEG: %v", err)
	}
	var obs struct {
		ObservationID string      `json:"observation_id"`
		Elements      []UIElement `json:"elements"`
	}
	if err := json.Unmarshal([]byte(out.Text), &obs); err != nil {
		t.Fatal(err)
	}
	if len(obs.Elements) != 2 {
		t.Fatalf("expected 2 elements, got %d", len(obs.Elements))
	}

	// Click e1 -> center (240, 120) in 1000x500 screenshot -> (480, 240) in 2000x1000 desktop.
	if _, err := c.Call(context.Background(), "u1", "click", Request{ObservationID: obs.ObservationID, ElementID: "e1"}); err != nil {
		t.Fatal(err)
	}
	if *b.last.X != 480 || *b.last.Y != 240 {
		t.Fatalf("wrong element_id click coords: (%d,%d)", *b.last.X, *b.last.Y)
	}

	// 2. Zoom into region (180, 80, 300, 200) and click e1 inside zoomed view.
	zx, zy, zw, zh := 180, 80, 300, 200
	zOut, err := c.Call(context.Background(), "u1", "observe", Request{X: &zx, Y: &zy, Width: &zw, Height: &zh})
	if err != nil {
		t.Fatal(err)
	}
	var zObs struct {
		ObservationID string      `json:"observation_id"`
		Elements      []UIElement `json:"elements"`
		ZoomRegion    *Rect       `json:"zoom_region"`
	}
	if err := json.Unmarshal([]byte(zOut.Text), &zObs); err != nil {
		t.Fatal(err)
	}
	if zObs.ZoomRegion == nil || zObs.ZoomRegion.X != 180 || len(zObs.Elements) == 0 {
		t.Fatalf("zoom observation missing region or re-based elements: %+v", zObs)
	}
	if _, err := c.Call(context.Background(), "u1", "click", Request{ObservationID: zObs.ObservationID, ElementID: "e1"}); err != nil {
		t.Fatal(err)
	}
	if *b.last.X != 480 || *b.last.Y != 240 {
		t.Fatalf("zoomed element_id mapped to wrong desktop coords: (%d,%d)", *b.last.X, *b.last.Y)
	}
}

func TestVisualDiffAndTargetPreview(t *testing.T) {
	a := makeSolidPNG(t, 200, 100, color.RGBA{R: 20, G: 20, B: 20, A: 255})
	b := makeSolidPNG(t, 200, 100, color.RGBA{R: 20, G: 20, B: 20, A: 255})
	c := makeSolidPNG(t, 200, 100, color.RGBA{R: 200, G: 200, B: 200, A: 255})

	ratio, changed := VisualDiff(a, b)
	if changed || ratio != 0 {
		t.Fatalf("identical images reported changed: ratio=%v changed=%v", ratio, changed)
	}
	ratio, changed = VisualDiff(a, c)
	if !changed || ratio < 0.9 {
		t.Fatalf("different images not detected: ratio=%v changed=%v", ratio, changed)
	}

	tx, ty := 100, 50
	preview, err := RenderTargetPreview(a, &tx, &ty, &UIElement{X: 80, Y: 30, Width: 40, Height: 40})
	if err != nil || len(preview) == 0 {
		t.Fatalf("RenderTargetPreview failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(preview)); err != nil {
		t.Fatalf("preview is not valid PNG: %v", err)
	}
}

func TestHostUserTakeoverDetection(t *testing.T) {
	b := &takeoverBackend{
		elements: []UIElement{{ID: "e1", Role: "AXButton", Label: "OK", Enabled: true, X: 100, Y: 100, Width: 40, Height: 20}},
	}
	c := New(b)
	id := observeID(t, c, "u1")
	if _, err := c.Call(context.Background(), "u1", "click", Request{ObservationID: id, ElementID: "e1"}); err != nil {
		t.Fatal(err)
	}
	// Simulate human physically moving mouse 200pt away.
	b.ptrX, b.ptrY = 800, 600
	id = observeID(t, c, "u1")
	_, err := c.Call(context.Background(), "u1", "click", Request{ObservationID: id, ElementID: "e1"})
	if !errors.Is(err, ErrUserTakeoverDetected) {
		t.Fatalf("expected ErrUserTakeoverDetected, got %v", err)
	}
	// Reset tracking -> resumes cleanly.
	c.ResetTakeoverTracking()
	b.escDown = false
	if _, err := c.Call(context.Background(), "u1", "click", Request{ObservationID: id, ElementID: "e1"}); err != nil {
		t.Fatalf("expected click to succeed after ResetTakeoverTracking, got %v", err)
	}
}

func TestExtendedActionsValidation(t *testing.T) {
	b := &takeoverBackend{
		elements: []UIElement{
			{ID: "e1", Role: "AXButton", Enabled: true, X: 10, Y: 10, Width: 20, Height: 20},
			{ID: "e2", Role: "AXButton", Enabled: true, X: 100, Y: 100, Width: 20, Height: 20},
		},
	}
	c := New(b)

	// Valid drag via element IDs.
	id := observeID(t, c, "u1")
	if _, err := c.Call(context.Background(), "u1", "drag", Request{ObservationID: id, FromElementID: "e1", ToElementID: "e2"}); err != nil {
		t.Fatalf("valid drag failed: %v", err)
	}
	// Valid hover.
	id = observeID(t, c, "u1")
	if _, err := c.Call(context.Background(), "u1", "hover", Request{ObservationID: id, ElementID: "e1"}); err != nil {
		t.Fatalf("valid hover failed: %v", err)
	}
	// Valid window action.
	id = observeID(t, c, "u1")
	if _, err := c.Call(context.Background(), "u1", "window", Request{ObservationID: id, WindowAction: "focus"}); err != nil {
		t.Fatalf("valid window action failed: %v", err)
	}
	// Invalid wait bounds.
	if _, err := c.Call(context.Background(), "u1", "wait", Request{Seconds: 0}); err == nil {
		t.Fatal("wait seconds=0 should fail")
	}
	if _, err := c.Call(context.Background(), "u1", "wait", Request{Seconds: 20}); err == nil {
		t.Fatal("wait seconds=20 should fail")
	}
}

type regionObserverBackend struct {
	takeoverBackend
	lastObserveReq Request
}

func (b *regionObserverBackend) ObserveWithOptions(_ context.Context, req Request) (Screen, []byte, error) {
	b.lastObserveReq = req
	// Simulate native Retina crop of a 600x400 desktop window at (400, 100) returned at 1200x800 pixels.
	crop := DesktopRect{X: 400, Y: 100, Width: 600, Height: 400}
	if req.DesktopCrop != nil {
		crop = *req.DesktopCrop
	}
	if req.Region != "" {
		crop = resolveRegionPreset(crop, req.Region)
	}
	pngData := makeSolidPNG(tDummy, 1200, 800, color.RGBA{R: 50, G: 60, B: 70, A: 255})
	return Screen{
		Display:       Display{ID: 1, Width: 2000, Height: 1000, Primary: true},
		Width:         1200,
		Height:        800,
		DesktopWidth:  2000,
		DesktopHeight: 1000,
		FrontmostPID:  42,
		Application:   "Google Chat",
		Accessibility: true,
		DesktopCrop:   &crop,
	}, pngData, nil
}

var tDummy *testing.T

func TestWindowOnlyAndRegionPresetNativeRetinaCropMapping(t *testing.T) {
	tDummy = t
	b := &regionObserverBackend{}
	c := New(b)

	// 1. Observe active window with right_half preset:
	// base window (400, 100, 600, 400) -> right_half = (700, 100, 300, 400).
	out, err := c.Call(context.Background(), "u1", "observe", Request{WindowOnly: true, Region: "right_half"})
	if err != nil {
		t.Fatal(err)
	}
	var obs struct {
		ObservationID string       `json:"observation_id"`
		DesktopCrop   *DesktopRect `json:"desktop_crop"`
	}
	if err := json.Unmarshal([]byte(out.Text), &obs); err != nil {
		t.Fatal(err)
	}
	if obs.DesktopCrop == nil || obs.DesktopCrop.X != 700 || obs.DesktopCrop.Width != 300 {
		t.Fatalf("unexpected desktop_crop: %+v", obs.DesktopCrop)
	}

	// 2. Click center (600, 400) of the 1200x800 cropped image -> desktop (700+150=850, 100+200=300).
	cx, cy := 600, 400
	if _, err := c.Call(context.Background(), "u1", "click", Request{ObservationID: obs.ObservationID, X: &cx, Y: &cy}); err != nil {
		t.Fatal(err)
	}
	if *b.last.X != 850 || *b.last.Y != 300 {
		t.Fatalf("expected desktop click (850, 300), got (%d, %d)", *b.last.X, *b.last.Y)
	}

	// 3. Invalid region preset must be rejected.
	if _, err := c.Call(context.Background(), "u1", "observe", Request{Region: "diagonal_corner"}); err == nil {
		t.Fatal("invalid region preset should fail validation")
	}
}

func TestAXStateAndBrowserDOMAreReadOnlyAndPreserveObservation(t *testing.T) {
	b := &takeoverBackend{
		elements: []UIElement{{ID: "e1", Role: "AXButton", Label: "OK", Enabled: true, X: 100, Y: 100, Width: 40, Height: 20}},
	}
	c := New(b)
	id := observeID(t, c, "u1")

	if _, err := c.Call(context.Background(), "u1", "ax_state", Request{Query: "선영", MaxDepth: 16, MaxNodes: 200}); err != nil {
		t.Fatalf("ax_state failed: %v", err)
	}
	if _, err := c.Call(context.Background(), "u1", "browser_dom", Request{Browser: "chrome", Query: "선영", MaxChars: 4000}); err != nil {
		t.Fatalf("browser_dom failed: %v", err)
	}
	// Neither read-only inspection call should consume the active observation_id.
	if _, err := c.Call(context.Background(), "u1", "click", Request{ObservationID: id, ElementID: "e1"}); err != nil {
		t.Fatalf("observation_id was unexpectedly invalidated by ax_state/browser_dom: %v", err)
	}
	// Bounds validation.
	if _, err := c.Call(context.Background(), "u1", "ax_state", Request{MaxDepth: 99}); err == nil {
		t.Fatal("ax_state max_depth=99 should fail validation")
	}
	if _, err := c.Call(context.Background(), "u1", "browser_dom", Request{MaxChars: 50000}); err == nil {
		t.Fatal("browser_dom max_chars=50000 should fail validation")
	}
}
