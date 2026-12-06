package web

import (
	"strings"
	"testing"
	"time"

	"github.com/Fridmak/maillens/internal/config"
	"github.com/Fridmak/maillens/internal/uimark"
)

func TestPageTitlesCarryTheWindowMarker(t *testing.T) {
	presenter := NewPresenter(time.UTC, time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC))
	pages := map[string]string{
		"digest":   RenderDigestAt(sampleDigest(), nil, presenter),
		"settings": RenderSettingsVersion(config.Default(), "", "", false, false, "", ""),
		"check":    RenderCheck(),
	}
	want := uimark.TitleSuffix + "</title>"
	for name, page := range pages {
		if !strings.Contains(page, want) {
			t.Fatalf("%s page has no window marker %q", name, want)
		}
	}
}
