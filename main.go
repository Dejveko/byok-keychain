package main

import (
	"embed"
	"io/fs"
	"log"
	"os"
	"sync"

	"byok-keychain/internal/appserver"
)

// Embed the static frontend bundle and window icon directly into the binary
// so the app ships as a single portable executable.

//go:embed ui/*
var embeddedUI embed.FS

//go:embed assets/icon.png
var embeddedIconPNG []byte

func main() {
	uiSub, err := fs.Sub(embeddedUI, "ui")
	if err != nil {
		log.Fatalf("failed to load embedded UI: %v", err)
	}

	store := appserver.NewStore(os.Getenv("BYOK_DATA_DIR"))
	initialSettings := store.LoadSettings()

	// Allow the HTTP settings handler to notify the native window frame
	// whenever the user switches between dark and light themes.
	var hookMu sync.RWMutex
	var themeHook func(string)

	srv, err := appserver.NewServer(store, uiSub, func(nextTheme string) {
		hookMu.RLock()
		fn := themeHook
		hookMu.RUnlock()
		if fn != nil {
			fn(nextTheme)
		}
	})
	if err != nil {
		log.Fatalf("failed to start local server: %v", err)
	}
	defer srv.Shutdown()

	err = runNativeWindow(
		srv.URL(),
		store.DataDir(),
		initialSettings.Theme,
		embeddedIconPNG,
		func(fn func(string)) {
			hookMu.Lock()
			themeHook = fn
			hookMu.Unlock()
		},
	)
	if err != nil {
		log.Fatalf("failed to launch window: %v", err)
	}
}
