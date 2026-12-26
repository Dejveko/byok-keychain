//go:build android

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// runNativeWindow on Android runs headless behind the native Android WebView shell.
// It prints the loopback URL to stdout and forwards theme updates as line events.
func runNativeWindow(
	url string,
	_ string,
	initialTheme string,
	_ []byte,
	registerThemeHook func(func(string)),
) error {
	if registerThemeHook != nil {
		registerThemeHook(func(nextTheme string) {
			fmt.Printf("THEME %s\n", nextTheme)
		})
	}
	fmt.Printf("THEME %s\n", initialTheme)
	fmt.Printf("READY %s\n", url)

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	return nil
}
