//go:build darwin && cgo

package computeruse

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const domSnapshotJS = `(function(q, maxChars){
  try {
    var rawText = (document.body && document.body.innerText) ? document.body.innerText : '';
    var lines = rawText.split(/\r?\n/).map(function(s){ return s.trim(); }).filter(Boolean);
    if (q) {
      var ql = q.toLowerCase();
      var matched = [];
      for (var i = 0; i < lines.length; i++) {
        if (lines[i].toLowerCase().indexOf(ql) !== -1) {
          var start = Math.max(0, i - 2);
          var end = Math.min(lines.length, i + 4);
          for (var j = start; j < end; j++) {
            if (matched.indexOf(lines[j]) === -1) matched.push(lines[j]);
          }
        }
      }
      if (matched.length > 0) lines = matched;
    }
    var text = lines.join('\n');
    if (text.length > maxChars) text = text.slice(0, maxChars) + '\n...(truncated)';
    var sels = 'a,button,input,textarea,select,[role="button"],[role="link"],[role="textbox"],[role="tab"],[role="menuitem"],[role="listitem"]';
    var nodes = document.querySelectorAll(sels);
    var items = [];
    for (var k = 0; k < nodes.length && items.length < 80; k++) {
      var el = nodes[k];
      var r = el.getBoundingClientRect();
      if (!r || r.width < 4 || r.height < 4) continue;
      if (r.bottom < 0 || r.top > window.innerHeight * 2) continue;
      var tag = el.tagName.toLowerCase();
      var isPwd = tag === 'input' && (el.type || '').toLowerCase() === 'password';
      var label = (el.getAttribute('aria-label') || el.innerText || el.getAttribute('placeholder') || el.getAttribute('title') || '').trim().replace(/\s+/g, ' ').slice(0, 120);
      if (!label && tag !== 'input' && tag !== 'textarea') continue;
      if (q && label.toLowerCase().indexOf(q.toLowerCase()) === -1) continue;
      var entry = {
        tag: tag,
        role: el.getAttribute('role') || '',
        label: label,
        rect: { x: Math.round(r.left), y: Math.round(r.top), w: Math.round(r.width), h: Math.round(r.height) }
      };
      if (isPwd) {
        entry.sensitive = true;
      } else if ((tag === 'input' || tag === 'textarea') && el.value) {
        entry.value = String(el.value).slice(0, 120);
      }
      if (el.href) entry.href = String(el.href).slice(0, 200);
      items.push(entry);
    }
    return JSON.stringify({
      title: document.title || '',
      url: location.href || '',
      text: text,
      elements: items
    });
  } catch (e) {
    return JSON.stringify({ error: String(e) });
  }
})`

func resolveBrowserAppName(requested, frontmost string) string {
	norm := strings.ToLower(strings.TrimSpace(requested))
	switch norm {
	case "chrome", "google chrome":
		return "Google Chrome"
	case "safari":
		return "Safari"
	case "edge", "microsoft edge":
		return "Microsoft Edge"
	case "brave", "brave browser":
		return "Brave Browser"
	case "arc":
		return "Arc"
	}
	f := strings.ToLower(strings.TrimSpace(frontmost))
	switch {
	case strings.Contains(f, "safari"):
		return "Safari"
	case strings.Contains(f, "edge"):
		return "Microsoft Edge"
	case strings.Contains(f, "brave"):
		return "Brave Browser"
	case strings.Contains(f, "arc"):
		return "Arc"
	case strings.Contains(f, "chrome"):
		return "Google Chrome"
	default:
		return "Google Chrome"
	}
}

func runAppleScript(ctx context.Context, script string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func readBrowserDOM(ctx context.Context, req Request, frontmostApp string) (json.RawMessage, error) {
	browser := resolveBrowserAppName(req.Browser, frontmostApp)
	maxChars := req.MaxChars
	if maxChars <= 0 {
		maxChars = 6000
	}
	if maxChars > 16000 {
		maxChars = 16000
	}
	qJSON, _ := json.Marshal(strings.TrimSpace(req.Query))
	jsCall := fmt.Sprintf("%s(%s, %d)", domSnapshotJS, string(qJSON), maxChars)
	jsEscaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ").Replace(jsCall)

	var tabMetaScript, domScript string
	if browser == "Safari" {
		tabMetaScript = `tell application "Safari"
if (count of windows) is 0 then return "NO_WINDOW"
set out to {}
repeat with t in tabs of front window
	set end of out to (name of t & " || " & URL of t)
end repeat
set AppleScript's text item delimiters to linefeed
return (name of current tab of front window) & linefeed & (URL of current tab of front window) & linefeed & "---TABS---" & linefeed & (out as text)
end tell`
		domScript = fmt.Sprintf(`tell application "Safari" to do JavaScript "%s" in current tab of front window`, jsEscaped)
	} else {
		tabMetaScript = fmt.Sprintf(`tell application %q
if (count of windows) is 0 then return "NO_WINDOW"
set out to {}
repeat with t in tabs of front window
	set end of out to (title of t & " || " & URL of t)
end repeat
set AppleScript's text item delimiters to linefeed
return (title of active tab of front window) & linefeed & (URL of active tab of front window) & linefeed & "---TABS---" & linefeed & (out as text)
end tell`, browser)
		domScript = fmt.Sprintf(`tell application %q to execute active tab of front window javascript "%s"`, browser, jsEscaped)
	}

	metaRaw, metaErr := runAppleScript(ctx, tabMetaScript)
	if metaErr != nil {
		return nil, fmt.Errorf("could not inspect %s tabs (ensure %s is running and Automation permission is granted): %w", browser, browser, metaErr)
	}
	if metaRaw == "NO_WINDOW" {
		return nil, fmt.Errorf("%s has no open window", browser)
	}

	result := map[string]any{
		"browser": browser,
	}
	parts := strings.SplitN(metaRaw, "\n---TABS---\n", 2)
	headerLines := strings.Split(parts[0], "\n")
	if len(headerLines) >= 1 {
		result["active_title"] = strings.TrimSpace(headerLines[0])
	}
	if len(headerLines) >= 2 {
		result["active_url"] = strings.TrimSpace(headerLines[1])
	}
	if len(parts) == 2 {
		tabs := []string{}
		for _, line := range strings.Split(parts[1], "\n") {
			if l := strings.TrimSpace(line); l != "" && len(tabs) < 40 {
				tabs = append(tabs, l)
			}
		}
		result["tabs"] = tabs
	}

	domRaw, domErr := runAppleScript(ctx, domScript)
	if domErr != nil {
		result["dom_available"] = false
		result["dom_note"] = fmt.Sprintf("JavaScript DOM snapshot is blocked by %s (%s). To enable full DOM reading, enable 'Allow JavaScript from Apple Events' in %s's Developer menu, or use computer_ax_state / computer_observe(window_only=true).", browser, compactSingleLine(domErr.Error(), 180), browser)
		return json.Marshal(result)
	}
	var dom map[string]any
	if json.Unmarshal([]byte(domRaw), &dom) == nil && dom != nil {
		result["dom_available"] = true
		result["dom"] = dom
	} else {
		result["dom_available"] = false
		result["dom_raw"] = compactSingleLine(domRaw, maxChars)
	}
	return json.Marshal(result)
}

func compactSingleLine(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
