package desktop

import "context"

// Config wires daemon callbacks into the native desktop tray & window runtime.
type Config struct {
	UIURL           string
	PromptText      string
	StatusText      func() string
	OnOpenBrowser   func()
	OnQuit          func()
	OnTerminalInput func(termID string, data []byte) bool
}

// Run starts the desktop tray & window loop on the calling goroutine (must be main goroutine on macOS)
// and blocks until Quit is called or ctx is cancelled.
func Run(ctx context.Context, cfg Config) {
	runPlatform(ctx, cfg)
}

// Supported reports whether native tray & window UI is compiled into this binary.
func Supported() bool {
	return supportedPlatform()
}

// ShowWindow creates (if needed) and brings the native Tunno window to the foreground.
func ShowWindow() {
	showWindowPlatform()
}

// SetTheme updates the native window chrome appearance (dark or light).
func SetTheme(isDark bool) {
	setThemePlatform(isDark)
}

// SetLanguage updates the native tray & menu titles between zh-CN and en-US (or "auto").
func SetLanguage(lang string) {
	setLanguagePlatform(lang)
}

// Quit stops the native desktop event loop cleanly.
func Quit() {
	quitPlatform()
}
