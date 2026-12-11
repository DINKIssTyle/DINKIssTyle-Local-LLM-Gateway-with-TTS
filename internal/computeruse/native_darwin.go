//go:build darwin && cgo

package computeruse

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices
#include <stdlib.h>
char *DKSTComputerExecute(const char *action, const char *arguments);
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"
)

type nativeBackend struct{}

func newNativeBackend() Backend       { return nativeBackend{} }
func (nativeBackend) Available() bool { return true }

func nativeCall(action string, req Request) (json.RawMessage, error) {
	args, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if action == "key" {
		var fields map[string]any
		if err := json.Unmarshal(args, &fields); err != nil {
			return nil, err
		}
		fields["key_code"] = KeyCodes[req.Key]
		args, err = json.Marshal(fields)
		if err != nil {
			return nil, err
		}
	}
	a, b := C.CString(action), C.CString(string(args))
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	result := C.DKSTComputerExecute(a, b)
	if result == nil {
		return nil, fmt.Errorf("native computer use returned no result")
	}
	defer C.free(unsafe.Pointer(result))
	raw := json.RawMessage(C.GoString(result))
	var status struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		return nil, err
	}
	if status.Error != "" {
		return nil, fmt.Errorf("%s", status.Error)
	}
	return raw, nil
}

func (nativeBackend) PointerState() (float64, float64, bool, error) {
	raw, err := nativeCall("pointer_state", Request{})
	if err != nil {
		return 0, 0, false, err
	}
	var state struct {
		X          float64 `json:"x"`
		Y          float64 `json:"y"`
		EscapeDown bool    `json:"escape_down"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return 0, 0, false, err
	}
	return state.X, state.Y, state.EscapeDown, nil
}

func (nativeBackend) Execute(ctx context.Context, action string, r Request) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if action == "browser_dom" {
		frontApp := ""
		if raw, err := nativeCall("list_apps", Request{}); err == nil {
			var apps struct {
				Applications []struct {
					Name      string `json:"name"`
					Frontmost bool   `json:"frontmost"`
				} `json:"applications"`
			}
			if json.Unmarshal(raw, &apps) == nil {
				for _, a := range apps.Applications {
					if a.Frontmost {
						frontApp = a.Name
						break
					}
				}
			}
		}
		return readBrowserDOM(ctx, r, frontApp)
	}
	if action == "launch_app" {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		launchRequest := r
		if bundleID := ApplicationBundleAlias(r.Application); bundleID != "" {
			launchRequest.Application = bundleID
		}
		resolved, err := nativeCall("resolve_app", launchRequest)
		if err != nil {
			return nil, err
		}
		var target struct {
			Application string `json:"application"`
		}
		if err := json.Unmarshal(resolved, &target); err != nil {
			return nil, err
		}
		// Arguments are passed directly to Launch Services, never to a shell.
		out, err := exec.CommandContext(ctx, "/usr/bin/open", "-a", target.Application).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("launch application: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return json.Marshal(map[string]any{"status": "launch_requested", "application": r.Application, "next": "Call computer_observe to verify the app opened and became frontmost."})
	}
	result, err := nativeCall(action, r)
	if err != nil || action != "switch_app" {
		return result, err
	}
	var activation struct {
		BundlePath string `json:"bundle_path"`
	}
	if err := json.Unmarshal(result, &activation); err != nil {
		return nil, err
	}
	if activation.BundlePath == "" {
		return result, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/open", "-a", activation.BundlePath).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("activation rejected and opening the existing app bundle failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return json.Marshal(map[string]any{"status": "activation_requested", "pid": r.PID, "next": "Call computer_observe to verify focus before input."})
}

type rawAXElement struct {
	ID        string  `json:"id"`
	Role      string  `json:"role"`
	Label     string  `json:"label,omitempty"`
	Value     string  `json:"value,omitempty"`
	Sensitive bool    `json:"sensitive,omitempty"`
	Enabled   bool    `json:"enabled"`
	Focused   bool    `json:"focused,omitempty"`
	DesktopX  float64 `json:"desktop_x"`
	DesktopY  float64 `json:"desktop_y"`
	DesktopW  float64 `json:"desktop_w"`
	DesktopH  float64 `json:"desktop_h"`
}

func (b nativeBackend) Observe(ctx context.Context, displayID uint32) (Screen, []byte, error) {
	return b.ObserveWithOptions(ctx, Request{DisplayID: displayID})
}

func frontmostWindowRect(windowsJSON json.RawMessage, frontPID int, displayBounds DesktopRect) (DesktopRect, bool) {
	if len(windowsJSON) == 0 || frontPID <= 0 {
		return DesktopRect{}, false
	}
	var wins []struct {
		PID    int `json:"pid"`
		Bounds struct {
			X      float64 `json:"X"`
			Y      float64 `json:"Y"`
			Width  float64 `json:"Width"`
			Height float64 `json:"Height"`
		} `json:"bounds"`
	}
	if json.Unmarshal(windowsJSON, &wins) != nil {
		return DesktopRect{}, false
	}
	var best DesktopRect
	bestArea := 0.0
	for _, w := range wins {
		if w.PID != frontPID {
			continue
		}
		candidate, ok := intersectDesktopRect(displayBounds, DesktopRect{
			X: w.Bounds.X, Y: w.Bounds.Y, Width: w.Bounds.Width, Height: w.Bounds.Height,
		})
		if !ok {
			continue
		}
		area := candidate.Width * candidate.Height
		if candidate.Width >= 120 && candidate.Height >= 100 {
			// Window list is ordered front-to-back by macOS; pick the first real window.
			return candidate, true
		}
		if area > bestArea {
			best = candidate
			bestArea = area
		}
	}
	if bestArea > 0 {
		return best, true
	}
	return DesktopRect{}, false
}

func cropImageRect(src image.Image, x0, y0, x1, y1 int) image.Image {
	b := src.Bounds()
	x0 = max(b.Min.X, min(b.Max.X, b.Min.X+x0))
	y0 = max(b.Min.Y, min(b.Max.Y, b.Min.Y+y0))
	x1 = max(x0, min(b.Max.X, b.Min.X+x1))
	y1 = max(y0, min(b.Max.Y, b.Min.Y+y1))
	if x1-x0 < 16 || y1-y0 < 16 {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	draw.Draw(dst, dst.Bounds(), src, image.Pt(x0, y0), draw.Src)
	return dst
}

func (nativeBackend) ObserveWithOptions(ctx context.Context, req Request) (Screen, []byte, error) {
	displayID := req.DisplayID
	raw, err := nativeCall("observe", Request{DisplayID: displayID})
	if err != nil {
		return Screen{}, nil, err
	}
	var screen Screen
	if err := json.Unmarshal(raw, &screen); err != nil {
		return Screen{}, nil, err
	}
	var extra struct {
		RawElements   []rawAXElement `json:"raw_elements"`
		CursorDesktop *struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		} `json:"cursor_desktop"`
	}
	_ = json.Unmarshal(raw, &extra)

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "dkst-computer-")
	if err != nil {
		return Screen{}, nil, err
	}
	defer os.RemoveAll(dir)
	path := dir + "/screen.png"
	capture, err := nativeCall("capture_display", Request{DisplayID: screen.Display.ID, Application: path})
	if err != nil {
		return Screen{}, nil, fmt.Errorf("screen capture failed: %w", err)
	}
	var options struct {
		LegacyPrimary bool `json:"legacy_primary"`
	}
	if err := json.Unmarshal(capture, &options); err != nil {
		return Screen{}, nil, err
	}
	if options.LegacyPrimary {
		if out, err := exec.CommandContext(ctx, "/usr/sbin/screencapture", "-x", "-D", "1", "-t", "png", path).CombinedOutput(); err != nil {
			return Screen{}, nil, fmt.Errorf("screen capture failed: %w: %s", err, strings.TrimSpace(string(out)))
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return Screen{}, nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return Screen{}, nil, fmt.Errorf("decode screenshot: %w", err)
	}

	displayRect := DesktopRect{
		X:      screen.Display.X,
		Y:      screen.Display.Y,
		Width:  screen.DesktopWidth,
		Height: screen.DesktopHeight,
	}
	activeRect := displayRect
	cropped := false

	if req.WindowOnly {
		if winRect, ok := frontmostWindowRect(screen.Windows, screen.FrontmostPID, displayRect); ok {
			activeRect = winRect
			cropped = true
		}
	}
	if req.DesktopCrop != nil {
		if clamped, ok := intersectDesktopRect(displayRect, *req.DesktopCrop); ok {
			activeRect = clamped
			cropped = true
		}
	}
	if req.Region != "" {
		preset := resolveRegionPreset(activeRect, req.Region)
		if clamped, ok := intersectDesktopRect(displayRect, preset); ok {
			activeRect = clamped
			cropped = true
		}
	}

	// Crop from the unscaled native Retina image BEFORE fitScreenshot so text
	// in zoomed regions or active windows keeps maximum 1:1 native sharpness.
	if cropped && screen.DesktopWidth > 0 && screen.DesktopHeight > 0 {
		nativeW := float64(img.Bounds().Dx())
		nativeH := float64(img.Bounds().Dy())
		rx0 := int(math.Floor((activeRect.X - displayRect.X) * nativeW / screen.DesktopWidth))
		ry0 := int(math.Floor((activeRect.Y - displayRect.Y) * nativeH / screen.DesktopHeight))
		rx1 := int(math.Ceil((activeRect.X + activeRect.Width - displayRect.X) * nativeW / screen.DesktopWidth))
		ry1 := int(math.Ceil((activeRect.Y + activeRect.Height - displayRect.Y) * nativeH / screen.DesktopHeight))
		img = cropImageRect(img, rx0, ry0, rx1, ry1)
		cropCopy := activeRect
		screen.DesktopCrop = &cropCopy
	}

	img = fitScreenshot(img)
	screen.Width, screen.Height = img.Bounds().Dx(), img.Bounds().Dy()

	// Map AX elements and cursor from desktop points to final screenshot pixels.
	if activeRect.Width > 0 && activeRect.Height > 0 {
		sx := float64(screen.Width) / activeRect.Width
		sy := float64(screen.Height) / activeRect.Height
		if len(extra.RawElements) > 0 {
			elements := make([]UIElement, 0, len(extra.RawElements))
			for _, re := range extra.RawElements {
				px := int(math.Round((re.DesktopX - activeRect.X) * sx))
				py := int(math.Round((re.DesktopY - activeRect.Y) * sy))
				pw := int(math.Round(re.DesktopW * sx))
				ph := int(math.Round(re.DesktopH * sy))
				x0 := max(0, px)
				y0 := max(0, py)
				x1 := min(screen.Width, px+pw)
				y1 := min(screen.Height, py+ph)
				if x1-x0 < 2 || y1-y0 < 2 {
					continue
				}
				elements = append(elements, UIElement{
					ID:        re.ID,
					Role:      re.Role,
					Label:     re.Label,
					Value:     re.Value,
					Sensitive: re.Sensitive,
					Enabled:   re.Enabled,
					Focused:   re.Focused,
					X:         x0,
					Y:         y0,
					Width:     x1 - x0,
					Height:    y1 - y0,
				})
			}
			screen.Elements = elements
		}
		if extra.CursorDesktop != nil {
			cx := int(math.Round((extra.CursorDesktop.X - activeRect.X) * sx))
			cy := int(math.Round((extra.CursorDesktop.Y - activeRect.Y) * sy))
			if cx >= 0 && cx < screen.Width && cy >= 0 && cy < screen.Height {
				screen.Cursor = &Point{X: cx, Y: cy}
			}
		}
	}

	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		return Screen{}, nil, err
	}
	// Refuse to associate a capture with the wrong foreground app or geometry.
	after, err := nativeCall("observe", Request{DisplayID: displayID})
	if err != nil {
		return Screen{}, nil, err
	}
	var current Screen
	if err := json.Unmarshal(after, &current); err != nil {
		return Screen{}, nil, err
	}
	if current.FrontmostPID != screen.FrontmostPID || current.Display != screen.Display {
		return Screen{}, nil, fmt.Errorf("desktop changed during capture; call computer_observe again")
	}
	if err := ctx.Err(); err != nil {
		return Screen{}, nil, err
	}
	return screen, encoded.Bytes(), nil
}

// Keep model input bounded while preserving crisp UI text and pixel origin.
func fitScreenshot(src image.Image) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 1440 && h <= 1440 {
		return src
	}
	if w >= h {
		h = max(1, h*1440/w)
		w = 1440
	} else {
		w = max(1, w*1440/h)
		h = 1440
	}
	return resizeBilinear(src, w, h)
}
