package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mobiumdev/mobium/internal/mobiumdriver"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
	"github.com/mobiumdev/mobium/internal/webview"
)

// SourceView is the result of app_source.
type SourceView struct {
	// Source is the hierarchy as the device-side server sent it, or in a
	// WebView the page's markup as it stands now. Empty when it was saved
	// to Path.
	Source string `json:"source"`
	// Path is where the source was saved, and Bytes its size.
	Path  string `json:"path,omitempty"`
	Bytes int    `json:"bytes,omitempty"`
	// Format is "xml" for a native screen and "html" for a page.
	Format string `json:"format"`
	// Units is what the source's geometry is in: "px" on Android, "pt" on
	// iOS — where map, taps and screenshots are in pixels, Scale times as
	// many. Absent for a page, whose geometry is CSS pixels.
	Units string  `json:"units,omitempty"`
	Scale float64 `json:"scale,omitempty"`
	// Redacted is how many password fields had their contents hidden.
	Redacted int    `json:"redacted"`
	Context  string `json:"context,omitempty"`
	Device   string `json:"device"`
}

func (h *Handlers) source(ctx context.Context, args map[string]interface{}) (*ToolsCallResult, error) {
	s, err := h.sessionFor(ctx, args)
	if err != nil {
		return nil, err
	}
	return h.sourceOn(ctx, s, args)
}

// maxSourceBytes bounds a source answered inline. Native screens measured
// 23KB to 85KB; a news front page 352KB and a long article's page 1.48MB.
// CHALLENGES 490.
const maxSourceBytes = 256 << 10

// sourceOn is app_source once the device is resolved.
//
// The source is the one answer that is not parsed on the way out, so it is
// the one that needs its passwords hidden separately — uitree.RedactSource,
// on the same terms the parsers use, and in a page by the script that
// serializes it.
func (h *Handlers) sourceOn(ctx context.Context, s *session, args map[string]interface{}) (*ToolsCallResult, error) {
	if s.web != nil {
		html, n, err := webview.Source(ctx, s.web)
		if err != nil {
			return nil, err
		}
		return sourceAnswer(html, SourceView{Format: "html", Redacted: n, Context: s.webCtx, Device: s.dev.Serial}, args)
	}
	r, ok := mobiumdriver.AsSourceReader(s.driver)
	if !ok {
		return nil, cannot(s, mobiumdriver.CapSource, "hand over the raw hierarchy — use app_map, or app_find")
	}
	src, err := r.Source(ctx)
	if err != nil {
		return nil, err
	}
	xml, n, err := uitree.RedactSource(src.XML)
	if err != nil {
		return nil, err
	}
	return sourceAnswer(string(xml), SourceView{
		Format: "xml", Units: src.Units, Scale: src.Scale, Redacted: n, Device: s.dev.Serial,
	}, args)
}

// sourceAnswer saves the source to path when one is given, returns it whole
// when the CLI or pipe asked for it to save (return_data), and otherwise
// answers it inline up to maxSourceBytes.
func sourceAnswer(src string, view SourceView, args map[string]interface{}) (*ToolsCallResult, error) {
	view.Bytes = len(src)
	if path := stringArg(args, "path"); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "save the source: %v", err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "save the source: %v", err)
		}
		view.Path = path
		return Result(SourceSavedMessage(view), view), nil
	}
	if len(src) > maxSourceBytes && !boolArg(args, "return_data") {
		return nil, mobiumerr.New(mobiumerr.InvalidArgument, "the %s source is %s, more than the %s one answer may carry",
			view.Format, kib(len(src)), kib(maxSourceBytes)).
			WithRemedy("save it to a file with path (mobium source -o FILE), or read the screen with app_map or app_text")
	}
	view.Source = src
	return Result(src, view), nil
}

// SourceSavedMessage is what a source saved to a file says.
func SourceSavedMessage(v SourceView) string {
	return fmt.Sprintf("saved the %s source to %s: %s", v.Format, v.Path, kib(v.Bytes))
}

func kib(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%dKB", n/1024)
}
