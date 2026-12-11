// Package computeruse controls the desktop of the gateway host, not the remote
// chat client's computer. All requests share one physical desktop.
package computeruse

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"sync"
	"time"
)

// ErrUserTakeoverDetected is returned when physical user mouse/ESC activity is
// detected on the host Mac during an automated desktop task.
var ErrUserTakeoverDetected = errors.New("host user interaction detected; pausing automated control")

// ApplicationBundleAlias resolves known localized names to a stable identity.
func ApplicationBundleAlias(name string) string {
	switch strings.ToLower(strings.Join(strings.Fields(name), "")) {
	case "findmy", "findmy.app", "나의찾기", "com.apple.findmy":
		return "com.apple.findmy"
	default:
		return ""
	}
}

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// DesktopRect describes a cropped/window-only observation area in macOS
// desktop points so pixel clicks map back accurately to full display space.
type DesktopRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type UIElement struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Label     string `json:"label,omitempty"`
	Value     string `json:"value,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
	Enabled   bool   `json:"enabled"`
	Focused   bool   `json:"focused,omitempty"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type Request struct {
	DisplayID     uint32   `json:"display_id,omitempty"`
	Display       *Display `json:"display_geometry,omitempty"`
	ObservationID string   `json:"observation_id,omitempty"`
	Application   string   `json:"application,omitempty"`
	PID           int      `json:"pid,omitempty"`
	ElementID     string   `json:"element_id,omitempty"`
	X             *int     `json:"x,omitempty"`
	Y             *int     `json:"y,omitempty"`
	Width         *int     `json:"width,omitempty"`
	Height        *int     `json:"height,omitempty"`
	FromElementID string   `json:"from_element_id,omitempty"`
	ToElementID   string   `json:"to_element_id,omitempty"`
	FromX         *int     `json:"from_x,omitempty"`
	FromY         *int     `json:"from_y,omitempty"`
	ToX           *int     `json:"to_x,omitempty"`
	ToY           *int     `json:"to_y,omitempty"`
	Caption       string   `json:"caption,omitempty"`
	Button        string   `json:"button,omitempty"`
	Clicks        int      `json:"clicks,omitempty"`
	Text          string   `json:"text,omitempty"`
	ClearFirst    bool     `json:"clear_first,omitempty"`
	Submit        bool     `json:"submit,omitempty"`
	Paste         bool     `json:"paste,omitempty"`
	Key           string   `json:"key,omitempty"`
	Modifiers     []string `json:"modifiers,omitempty"`
	Direction     string   `json:"direction,omitempty"`
	Amount        int      `json:"amount,omitempty"`
	Seconds       int      `json:"seconds,omitempty"`
	UntilChange   bool     `json:"until_change,omitempty"`
	WindowAction  string       `json:"window_action,omitempty"`
	WindowTitle   string       `json:"window_title,omitempty"`
	AnnotateSoM   *bool        `json:"annotate_som,omitempty"`
	WindowOnly    bool         `json:"window_only,omitempty"`
	Region        string       `json:"region,omitempty"`
	DesktopCrop   *DesktopRect `json:"desktop_crop,omitempty"`
	Query         string       `json:"query,omitempty"`
	MaxDepth      int          `json:"max_depth,omitempty"`
	MaxNodes      int          `json:"max_nodes,omitempty"`
	Browser       string       `json:"browser,omitempty"`
	MaxChars      int          `json:"max_chars,omitempty"`
}

type Display struct {
	ID      uint32  `json:"id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Primary bool    `json:"primary"`
}

type Screen struct {
	Display       Display         `json:"display"`
	Displays      []Display       `json:"displays,omitempty"`
	Width         int             `json:"width"`
	Height        int             `json:"height"`
	DesktopWidth  float64         `json:"desktop_width"`
	DesktopHeight float64         `json:"desktop_height"`
	FrontmostPID  int             `json:"frontmost_pid"`
	Application   string          `json:"application"`
	Accessibility bool            `json:"accessibility"`
	Windows       json.RawMessage `json:"windows,omitempty"`
	Elements      []UIElement     `json:"elements,omitempty"`
	Cursor        *Point          `json:"cursor,omitempty"`
	ZoomRegion    *Rect           `json:"zoom_region,omitempty"`
	DesktopCrop   *DesktopRect    `json:"desktop_crop,omitempty"`
	ScreenChanged *bool           `json:"screen_changed,omitempty"`
	ChangeRatio   float64         `json:"change_ratio,omitempty"`
}

type Backend interface {
	Available() bool
	Observe(context.Context, uint32) (Screen, []byte, error)
	Execute(context.Context, string, Request) (json.RawMessage, error)
}

// RegionObserver is optionally implemented by native backends to crop active
// windows or zoom regions directly from the unscaled native Retina image before
// downscaling to 1440px.
type RegionObserver interface {
	ObserveWithOptions(context.Context, Request) (Screen, []byte, error)
}

// TakeoverDetector is optionally implemented by native backends to detect
// physical host mouse movement or Escape key presses during automated runs.
type TakeoverDetector interface {
	PointerState() (x, y float64, escapeDown bool, err error)
}

type Output struct {
	Text     string
	PNG      []byte
	MIMEType string
	RawPNG   []byte
}

// ObservationSnapshot is a read-only view of the controller's latest capture
// used by the safety/preview layer before executing an action.
type ObservationSnapshot struct {
	ID     string
	Owner  string
	Screen Screen
	RawPNG []byte
}

type observation struct {
	id, owner string
	at        time.Time
	screen    Screen
	png       []byte
	// Full display pixel size prior to any zoom crop, used for coordinate mapping.
	fullWidth  int
	fullHeight int
}

// Controller serializes capture and input, and rejects coordinates from an old
// screenshot or another conversation. Each input consumes its observation.
type Controller struct {
	mu              sync.Mutex
	backend         Backend
	last            observation
	prevOwnerPNG    map[string][]byte
	lastAgentOwner  string
	lastAgentPt     *struct{ X, Y float64 }
	lastAgentAction time.Time
}

func New(backend Backend) *Controller {
	return &Controller{
		backend:      backend,
		prevOwnerPNG: map[string][]byte{},
	}
}

func (c *Controller) Available() bool { return c.backend.Available() }

// LatestObservation returns a copy of the latest active observation for owner.
func (c *Controller) LatestObservation(owner string) (ObservationSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last.id == "" || c.last.owner != owner || time.Since(c.last.at) > 5*time.Minute {
		return ObservationSnapshot{}, false
	}
	return ObservationSnapshot{
		ID:     c.last.id,
		Owner:  c.last.owner,
		Screen: c.last.screen,
		RawPNG: c.last.png,
	}, true
}

// ResetTakeoverTracking clears expected pointer tracking (e.g. after user
// resumes from a pause or finishes a manual takeover).
func (c *Controller) ResetTakeoverTracking() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastAgentPt = nil
	c.lastAgentOwner = ""
}

// CheckUserTakeover checks if the host user pressed Escape or physically moved
// the mouse significantly (>45pt) since the last automated pointer action.
func (c *Controller) CheckUserTakeover(owner string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.checkUserTakeoverLocked(owner)
}

func (c *Controller) checkUserTakeoverLocked(owner string) bool {
	td, ok := c.backend.(TakeoverDetector)
	if !ok {
		return false
	}
	px, py, escDown, err := td.PointerState()
	if err != nil {
		return false
	}
	if escDown {
		return true
	}
	if c.lastAgentPt != nil && c.lastAgentOwner == owner && time.Since(c.lastAgentAction) < 2*time.Minute {
		dx := px - c.lastAgentPt.X
		dy := py - c.lastAgentPt.Y
		if math.Hypot(dx, dy) > 45.0 {
			return true
		}
	}
	return false
}

func (c *Controller) recordAgentPointerLocked(owner string, x, y float64) {
	c.lastAgentOwner = owner
	c.lastAgentPt = &struct{ X, Y float64 }{X: x, Y: y}
	c.lastAgentAction = time.Now()
}

func (c *Controller) Call(ctx context.Context, owner, action string, req Request) (Output, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Output{}, err
	}
	if !c.Available() {
		return Output{}, fmt.Errorf("computer use is unavailable on this platform")
	}
	if err := validate(action, req); err != nil {
		return Output{}, err
	}
	if action == "wait" {
		return c.handleWaitLocked(ctx, owner, req)
	}
	if action == "observe" {
		return c.handleObserveLocked(ctx, owner, req)
	}
	if action == "screenshot" {
		return c.handleScreenshotLocked(ctx, owner, req)
	}
	if action == "list_apps" || action == "ax_state" || action == "browser_dom" {
		raw, err := c.backend.Execute(ctx, action, req)
		return Output{Text: string(raw)}, err
	}
	if action != "launch_app" && action != "switch_app" {
		if c.checkUserTakeoverLocked(owner) {
			c.lastAgentPt = nil
			return Output{}, ErrUserTakeoverDetected
		}
		last := c.last
		if last.id == "" || last.id != req.ObservationID || last.owner != owner || time.Since(last.at) > 5*time.Minute {
			return Output{}, fmt.Errorf("missing, expired or consumed observation_id; call computer_observe before input")
		}
		if err := resolveAndMapCoordinates(&req, last); err != nil {
			return Output{}, err
		}
		// The backend checks this again immediately before posting input.
		req.PID = last.screen.FrontmostPID
		req.Display = &last.screen.Display
	}
	c.last = observation{}
	raw, err := c.backend.Execute(ctx, action, req)
	if err == nil {
		if action == "click" || action == "hover" || (action == "scroll" && req.X != nil && req.Y != nil) {
			c.recordAgentPointerLocked(owner, float64(*req.X), float64(*req.Y))
		} else if action == "drag" && req.ToX != nil && req.ToY != nil {
			c.recordAgentPointerLocked(owner, float64(*req.ToX), float64(*req.ToY))
		}
	}
	return Output{Text: string(raw)}, err
}

func (c *Controller) handleWaitLocked(ctx context.Context, owner string, req Request) (Output, error) {
	secs := req.Seconds
	if secs <= 0 {
		secs = 2
	}
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	prevPNG := c.prevOwnerPNG[owner]
	changedEarly := false
	elapsed := time.Duration(0)
	started := time.Now()
	for time.Now().Before(deadline) {
		if c.checkUserTakeoverLocked(owner) {
			return Output{}, ErrUserTakeoverDetected
		}
		sleepDur := 400 * time.Millisecond
		if rem := time.Until(deadline); rem < sleepDur {
			sleepDur = rem
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			c.mu.Lock()
			return Output{}, ctx.Err()
		case <-time.After(sleepDur):
		}
		c.mu.Lock()
		if req.UntilChange && len(prevPNG) > 0 {
			_, curPNG, err := c.backend.Observe(ctx, req.DisplayID)
			if err == nil {
				if _, changed := VisualDiff(prevPNG, curPNG); changed {
					changedEarly = true
					break
				}
			}
		}
	}
	elapsed = time.Since(started).Round(10 * time.Millisecond)
	raw, _ := json.Marshal(map[string]any{
		"status":        "waited",
		"elapsed_ms":    elapsed.Milliseconds(),
		"changed_early": changedEarly,
	})
	return Output{Text: string(raw)}, nil
}

func (c *Controller) handleObserveLocked(ctx context.Context, owner string, req Request) (Output, error) {
	prevObs := c.last
	// If the caller passed pixel-space crop coordinates (x, y, width, height)
	// and we have a recent observation for this owner, convert them into
	// desktop points so native Retina backends can crop BEFORE downscaling.
	if req.DesktopCrop == nil && req.X != nil && req.Y != nil && req.Width != nil && req.Height != nil {
		if prevObs.id != "" && prevObs.owner == owner && prevObs.screen.Width > 0 && prevObs.screen.Height > 0 {
			base := DesktopRect{
				X:      prevObs.screen.Display.X,
				Y:      prevObs.screen.Display.Y,
				Width:  prevObs.screen.DesktopWidth,
				Height: prevObs.screen.DesktopHeight,
			}
			if prevObs.screen.DesktopCrop != nil {
				base = *prevObs.screen.DesktopCrop
			}
			dx := base.X + float64(*req.X)*base.Width/float64(prevObs.screen.Width)
			dy := base.Y + float64(*req.Y)*base.Height/float64(prevObs.screen.Height)
			dw := float64(*req.Width) * base.Width / float64(prevObs.screen.Width)
			dh := float64(*req.Height) * base.Height / float64(prevObs.screen.Height)
			if dw >= 32 && dh >= 32 {
				req.DesktopCrop = &DesktopRect{X: dx, Y: dy, Width: dw, Height: dh}
			}
		}
	}

	c.last = observation{}
	var screen Screen
	var rawPNG []byte
	var err error
	nativeCropped := false
	if ro, ok := c.backend.(RegionObserver); ok && (req.WindowOnly || req.Region != "" || req.DesktopCrop != nil) {
		screen, rawPNG, err = ro.ObserveWithOptions(ctx, req)
		nativeCropped = err == nil && screen.DesktopCrop != nil
	} else {
		screen, rawPNG, err = c.backend.Observe(ctx, req.DisplayID)
	}
	if err != nil {
		return Output{}, err
	}
	if screen.Width <= 0 || screen.Height <= 0 || screen.DesktopWidth <= 0 || screen.DesktopHeight <= 0 || len(rawPNG) == 0 {
		return Output{}, fmt.Errorf("desktop capture returned invalid dimensions or an empty image")
	}
	fullW, fullH := screen.Width, screen.Height
	if !nativeCropped && req.DesktopCrop == nil && req.Region == "" && !req.WindowOnly {
		if prev, ok := c.prevOwnerPNG[owner]; ok && len(prev) > 0 {
			ratio, changed := VisualDiff(prev, rawPNG)
			screen.ScreenChanged = &changed
			screen.ChangeRatio = ratio
		}
		c.prevOwnerPNG[owner] = rawPNG
	}

	// Fallback pixel-space crop when backend does not implement RegionObserver.
	viewPNG := rawPNG
	if !nativeCropped {
		cropX, cropY, cropW, cropH, hasCrop := 0, 0, 0, 0, false
		if req.X != nil && req.Y != nil && req.Width != nil && req.Height != nil {
			cropX, cropY, cropW, cropH, hasCrop = *req.X, *req.Y, *req.Width, *req.Height, true
		} else if req.Region != "" {
			r := resolveRegionPreset(DesktopRect{X: 0, Y: 0, Width: float64(screen.Width), Height: float64(screen.Height)}, req.Region)
			cropX, cropY, cropW, cropH, hasCrop = int(math.Floor(r.X)), int(math.Floor(r.Y)), int(math.Floor(r.Width)), int(math.Floor(r.Height)), true
		}
		if hasCrop {
			croppedPNG, cw, ch, cropErr := cropPNG(rawPNG, cropX, cropY, cropW, cropH)
			if cropErr != nil {
				return Output{}, cropErr
			}
			viewPNG = croppedPNG
			screen.ZoomRegion = &Rect{X: cropX, Y: cropY, Width: cw, Height: ch}
			screen.Width, screen.Height = cw, ch
			var zoomed []UIElement
			for _, el := range screen.Elements {
				if el.X+el.Width <= cropX || el.X >= cropX+cw || el.Y+el.Height <= cropY || el.Y >= cropY+ch {
					continue
				}
				el.X = max(0, el.X-cropX)
				el.Y = max(0, el.Y-cropY)
				el.Width = min(cw-el.X, el.Width)
				el.Height = min(ch-el.Y, el.Height)
				if el.Width >= 2 && el.Height >= 2 {
					zoomed = append(zoomed, el)
				}
			}
			screen.Elements = zoomed
			if screen.Cursor != nil {
				cx, cy := screen.Cursor.X-cropX, screen.Cursor.Y-cropY
				if cx >= 0 && cx < cw && cy >= 0 && cy < ch {
					screen.Cursor = &Point{X: cx, Y: cy}
				} else {
					screen.Cursor = nil
				}
			}
		}
	}

	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return Output{}, err
	}
	c.last = observation{
		id:         hex.EncodeToString(token[:]),
		owner:      owner,
		at:         time.Now(),
		screen:     screen,
		png:        viewPNG,
		fullWidth:  fullW,
		fullHeight: fullH,
	}

	// Render SoM overlay + JPEG compression for local VLM efficiency.
	annotate := true
	if req.AnnotateSoM != nil {
		annotate = *req.AnnotateSoM
	}
	var vlmImg []byte
	var mimeType string
	if annotate && len(screen.Elements) > 0 {
		vlmImg, mimeType = RenderSoM(viewPNG, screen.Elements, screen.Cursor)
	} else {
		vlmImg, mimeType = EncodeObservationJPEG(viewPNG)
	}

	raw, err := json.Marshal(struct {
		Screen
		ObservationID string `json:"observation_id"`
		Coordinates   string `json:"coordinates"`
	}{
		screen,
		c.last.id,
		"Prefer element_id from elements when clicking, hovering, scrolling, or dragging. For small text or messages, call computer_observe with window_only=true or region (top_left, top_right, bottom_left, bottom_right, center, left_half, right_half, top_half, bottom_half) or x/y/width/height for native Retina zoom.",
	})
	return Output{Text: string(raw), PNG: vlmImg, MIMEType: mimeType, RawPNG: viewPNG}, err
}

// resolveRegionPreset computes a sub-rectangle of base for a named region preset.
func resolveRegionPreset(base DesktopRect, preset string) DesktopRect {
	halfW := base.Width / 2
	halfH := base.Height / 2
	switch preset {
	case "top_left":
		return DesktopRect{X: base.X, Y: base.Y, Width: halfW, Height: halfH}
	case "top_right":
		return DesktopRect{X: base.X + halfW, Y: base.Y, Width: halfW, Height: halfH}
	case "bottom_left":
		return DesktopRect{X: base.X, Y: base.Y + halfH, Width: halfW, Height: halfH}
	case "bottom_right":
		return DesktopRect{X: base.X + halfW, Y: base.Y + halfH, Width: halfW, Height: halfH}
	case "center":
		return DesktopRect{X: base.X + base.Width*0.2, Y: base.Y + base.Height*0.2, Width: base.Width * 0.6, Height: base.Height * 0.6}
	case "left_half":
		return DesktopRect{X: base.X, Y: base.Y, Width: halfW, Height: base.Height}
	case "right_half":
		return DesktopRect{X: base.X + halfW, Y: base.Y, Width: halfW, Height: base.Height}
	case "top_half":
		return DesktopRect{X: base.X, Y: base.Y, Width: base.Width, Height: halfH}
	case "bottom_half":
		return DesktopRect{X: base.X, Y: base.Y + halfH, Width: base.Width, Height: halfH}
	default:
		return base
	}
}

// intersectDesktopRect clamps r into bounds and returns ok=false if too small.
func intersectDesktopRect(bounds, r DesktopRect) (DesktopRect, bool) {
	x0 := math.Max(bounds.X, r.X)
	y0 := math.Max(bounds.Y, r.Y)
	x1 := math.Min(bounds.X+bounds.Width, r.X+r.Width)
	y1 := math.Min(bounds.Y+bounds.Height, r.Y+r.Height)
	if x1-x0 < 32 || y1-y0 < 32 {
		return DesktopRect{}, false
	}
	return DesktopRect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}, true
}

func (c *Controller) handleScreenshotLocked(ctx context.Context, owner string, req Request) (Output, error) {
	srcPNG := c.last.png
	screen := c.last.screen
	displayMismatch := req.DisplayID != 0 && screen.Display.ID != req.DisplayID
	if len(srcPNG) == 0 || c.last.owner != owner || time.Since(c.last.at) > 5*time.Minute || displayMismatch {
		var err error
		screen, srcPNG, err = c.backend.Observe(ctx, req.DisplayID)
		if err != nil {
			return Output{}, err
		}
		if screen.Width <= 0 || screen.Height <= 0 || len(srcPNG) == 0 {
			return Output{}, fmt.Errorf("desktop capture returned invalid dimensions or an empty image")
		}
	}
	outPNG := srcPNG
	outW, outH := screen.Width, screen.Height
	cropped := false
	if req.X != nil && req.Y != nil && req.Width != nil && req.Height != nil {
		var err error
		outPNG, outW, outH, err = cropPNG(srcPNG, *req.X, *req.Y, *req.Width, *req.Height)
		if err != nil {
			return Output{}, err
		}
		cropped = true
	}
	raw, err := json.Marshal(map[string]any{
		"status":      "captured",
		"width":       outW,
		"height":      outH,
		"cropped":     cropped,
		"caption":     req.Caption,
		"application": screen.Application,
		"note":        "Screenshot captured and will be attached to the final reply.",
	})
	return Output{Text: string(raw), PNG: outPNG, MIMEType: "image/png", RawPNG: outPNG}, err
}

func findElement(elements []UIElement, id string) (UIElement, bool) {
	for _, el := range elements {
		if el.ID == id {
			return el, true
		}
	}
	return UIElement{}, false
}

func mapPixelToDesktop(px, py int, last observation) (int, int, error) {
	if px < 0 || px >= last.screen.Width || py < 0 || py >= last.screen.Height {
		return 0, 0, fmt.Errorf("coordinates (%d,%d) are outside the observed screenshot (%dx%d)", px, py, last.screen.Width, last.screen.Height)
	}
	if last.screen.DesktopCrop != nil {
		crop := last.screen.DesktopCrop
		dx := int(math.Floor(crop.X + float64(px)*crop.Width/float64(last.screen.Width)))
		dy := int(math.Floor(crop.Y + float64(py)*crop.Height/float64(last.screen.Height)))
		return dx, dy, nil
	}
	fullX, fullY := px, py
	fullW, fullH := last.fullWidth, last.fullHeight
	if fullW <= 0 || fullH <= 0 {
		fullW, fullH = last.screen.Width, last.screen.Height
	}
	if last.screen.ZoomRegion != nil {
		fullX += last.screen.ZoomRegion.X
		fullY += last.screen.ZoomRegion.Y
	}
	dx := int(math.Floor(last.screen.Display.X + float64(fullX)*last.screen.DesktopWidth/float64(fullW)))
	dy := int(math.Floor(last.screen.Display.Y + float64(fullY)*last.screen.DesktopHeight/float64(fullH)))
	return dx, dy, nil
}

func resolveAndMapCoordinates(req *Request, last observation) error {
	if req.ElementID != "" {
		el, ok := findElement(last.screen.Elements, req.ElementID)
		if !ok {
			return fmt.Errorf("unknown element_id %q in current observation", req.ElementID)
		}
		cx := el.X + el.Width/2
		cy := el.Y + el.Height/2
		req.X, req.Y = &cx, &cy
	}
	if req.X != nil && req.Y != nil {
		dx, dy, err := mapPixelToDesktop(*req.X, *req.Y, last)
		if err != nil {
			return err
		}
		req.X, req.Y = &dx, &dy
	}
	if req.FromElementID != "" {
		el, ok := findElement(last.screen.Elements, req.FromElementID)
		if !ok {
			return fmt.Errorf("unknown from_element_id %q in current observation", req.FromElementID)
		}
		cx, cy := el.X+el.Width/2, el.Y+el.Height/2
		req.FromX, req.FromY = &cx, &cy
	}
	if req.ToElementID != "" {
		el, ok := findElement(last.screen.Elements, req.ToElementID)
		if !ok {
			return fmt.Errorf("unknown to_element_id %q in current observation", req.ToElementID)
		}
		cx, cy := el.X+el.Width/2, el.Y+el.Height/2
		req.ToX, req.ToY = &cx, &cy
	}
	if req.FromX != nil && req.FromY != nil {
		dx, dy, err := mapPixelToDesktop(*req.FromX, *req.FromY, last)
		if err != nil {
			return err
		}
		req.FromX, req.FromY = &dx, &dy
	}
	if req.ToX != nil && req.ToY != nil {
		dx, dy, err := mapPixelToDesktop(*req.ToX, *req.ToY, last)
		if err != nil {
			return err
		}
		req.ToX, req.ToY = &dx, &dy
	}
	return nil
}

func validateModifiers(mods []string) error {
	if len(mods) > 4 {
		return fmt.Errorf("at most four modifiers are supported")
	}
	for _, m := range mods {
		if m != "command" && m != "control" && m != "option" && m != "shift" {
			return fmt.Errorf("unsupported modifier %q", m)
		}
	}
	return nil
}

func validate(action string, r Request) error {
	switch action {
	case "observe":
		hasAny := r.X != nil || r.Y != nil || r.Width != nil || r.Height != nil
		hasAll := r.X != nil && r.Y != nil && r.Width != nil && r.Height != nil
		if hasAny && !hasAll {
			return fmt.Errorf("x, y, width, and height must all be provided when zooming an observation")
		}
		if hasAll && (*r.Width < 32 || *r.Height < 32) {
			return fmt.Errorf("zoom width and height must be at least 32 pixels")
		}
		if r.Region != "" {
			switch r.Region {
			case "top_left", "top_right", "bottom_left", "bottom_right", "center", "left_half", "right_half", "top_half", "bottom_half":
			default:
				return fmt.Errorf("unsupported region preset %q", r.Region)
			}
		}
	case "list_apps":
	case "ax_state":
		if r.PID < 0 || r.PID > 2147483647 {
			return fmt.Errorf("pid must be a non-negative running application PID")
		}
		if r.MaxDepth < 0 || r.MaxDepth > 24 {
			return fmt.Errorf("max_depth must be between 1 and 24")
		}
		if r.MaxNodes < 0 || r.MaxNodes > 300 {
			return fmt.Errorf("max_nodes must be between 1 and 300")
		}
	case "browser_dom":
		if r.MaxChars < 0 || r.MaxChars > 16000 {
			return fmt.Errorf("max_chars must be between 100 and 16000")
		}
	case "wait":
		if r.Seconds < 1 || r.Seconds > 15 {
			return fmt.Errorf("seconds must be between 1 and 15")
		}
	case "screenshot":
		hasAny := r.X != nil || r.Y != nil || r.Width != nil || r.Height != nil
		hasAll := r.X != nil && r.Y != nil && r.Width != nil && r.Height != nil
		if hasAny && !hasAll {
			return fmt.Errorf("x, y, width, and height must all be provided when cropping a screenshot")
		}
		if hasAll && (*r.Width < 16 || *r.Height < 16) {
			return fmt.Errorf("crop width and height must be at least 16 pixels")
		}
		if len([]rune(r.Caption)) > 200 {
			return fmt.Errorf("caption must be at most 200 characters")
		}
	case "launch_app":
		if len(r.Application) == 0 || len(r.Application) > 1024 || r.Application[0] == '-' {
			return fmt.Errorf("application must be an app name, bundle ID or absolute .app path")
		}
	case "switch_app":
		if r.PID <= 0 || r.PID > 2147483647 {
			return fmt.Errorf("pid must identify a running application from computer_list_apps")
		}
	case "click":
		if r.ElementID == "" && (r.X == nil || r.Y == nil) {
			return fmt.Errorf("element_id or both x and y are required")
		}
		if r.Button != "" && r.Button != "left" && r.Button != "right" {
			return fmt.Errorf("button must be left or right")
		}
		if r.Clicks < 0 || r.Clicks > 3 {
			return fmt.Errorf("clicks must be 1, 2 or 3")
		}
		if err := validateModifiers(r.Modifiers); err != nil {
			return err
		}
	case "hover":
		if r.ElementID == "" && (r.X == nil || r.Y == nil) {
			return fmt.Errorf("element_id or both x and y are required for hover")
		}
	case "drag":
		hasFrom := r.FromElementID != "" || (r.FromX != nil && r.FromY != nil)
		hasTo := r.ToElementID != "" || (r.ToX != nil && r.ToY != nil)
		if !hasFrom || !hasTo {
			return fmt.Errorf("drag requires start (from_element_id or from_x/from_y) and end (to_element_id or to_x/to_y)")
		}
	case "window":
		switch r.WindowAction {
		case "focus", "raise", "minimize", "maximize":
		case "move":
			if r.X == nil || r.Y == nil {
				return fmt.Errorf("window move requires x and y")
			}
		case "resize":
			if r.Width == nil || r.Height == nil || *r.Width < 100 || *r.Height < 100 {
				return fmt.Errorf("window resize requires width and height >= 100")
			}
		default:
			return fmt.Errorf("window_action must be focus, raise, minimize, maximize, move, or resize")
		}
	case "type":
		if len([]rune(r.Text)) == 0 || len([]rune(r.Text)) > 2000 {
			return fmt.Errorf("text must contain 1 to 2000 characters")
		}
	case "key":
		if _, ok := KeyCodes[r.Key]; !ok {
			return fmt.Errorf("unsupported key %q; use a named key or lowercase ASCII letter/digit", r.Key)
		}
		if err := validateModifiers(r.Modifiers); err != nil {
			return err
		}
	case "scroll":
		if r.Direction != "up" && r.Direction != "down" && r.Direction != "left" && r.Direction != "right" {
			return fmt.Errorf("direction must be up, down, left or right")
		}
		if r.Amount < 1 || r.Amount > 20 {
			return fmt.Errorf("amount must be 1 to 20 scroll lines")
		}
		if (r.X != nil) != (r.Y != nil) {
			return fmt.Errorf("scroll x and y must both be provided when targeting coordinates")
		}
	default:
		return fmt.Errorf("unknown computer action %q", action)
	}
	return nil
}

// macOS virtual key codes. Text input uses Unicode events instead of this map.
var KeyCodes = map[string]int{
	"a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9, "b": 11,
	"q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17, "1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23,
	"9": 25, "7": 26, "8": 28, "0": 29, "o": 31, "u": 32, "i": 34, "p": 35, "l": 37, "j": 38, "k": 40, "n": 45, "m": 46,
	"enter": 36, "tab": 48, "space": 49, "backspace": 51, "escape": 53, "home": 115, "pageup": 116, "delete": 117, "end": 119, "pagedown": 121,
	"left": 123, "right": 124, "down": 125, "up": 126,
	"f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97, "f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111,
}

var Default = New(newNativeBackend())

func cropPNG(src []byte, x, y, width, height int) ([]byte, int, int, error) {
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode screenshot for crop: %w", err)
	}
	b := img.Bounds()
	x0 := max(b.Min.X, b.Min.X+x)
	y0 := max(b.Min.Y, b.Min.Y+y)
	x1 := min(b.Max.X, b.Min.X+x+width)
	y1 := min(b.Max.Y, b.Min.Y+y+height)
	if x1-x0 < 16 || y1-y0 < 16 {
		return nil, 0, 0, fmt.Errorf("crop region (%d,%d,%d,%d) is outside the screenshot (%dx%d)", x, y, width, height, b.Dx(), b.Dy())
	}
	dst := image.NewRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	draw.Draw(dst, dst.Bounds(), img, image.Pt(x0, y0), draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), x1 - x0, y1 - y0, nil
}
