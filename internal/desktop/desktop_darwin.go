//go:build darwin && cgo

package desktop

/*
#cgo CFLAGS: -fobjc-arc -Wno-nullability-completeness
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#include <stdlib.h>

void desktopInitAndRun(const char *uiURL, const char *promptText, const void *appIconBytes, int appIconLen, const void *trayIconBytes, int trayIconLen);
void desktopShowWindow(void);
void desktopUpdateStatus(const char *title);
void desktopSetTheme(int isDark);
void desktopSetLanguage(int mode);
void desktopQuit(void);
*/
import "C"

import (
	"context"
	_ "embed"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

//go:embed assets/appicon.png
var appIconPNG []byte

//go:embed assets/trayicon.png
var trayIconPNG []byte

var (
	cbMu      sync.RWMutex
	activeCfg Config
)

//export goDesktopOpenBrowser
func goDesktopOpenBrowser() {
	cbMu.RLock()
	fn := activeCfg.OnOpenBrowser
	cbMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

//export goDesktopQuit
func goDesktopQuit() {
	cbMu.RLock()
	fn := activeCfg.OnQuit
	cbMu.RUnlock()
	if fn != nil {
		go fn()
	}
}

//export goDesktopTerminalInput
func goDesktopTerminalInput(termID *C.char, data unsafe.Pointer, length C.int) C.int {
	if termID == nil || data == nil || length <= 0 {
		return 0
	}
	cbMu.RLock()
	fn := activeCfg.OnTerminalInput
	cbMu.RUnlock()
	if fn != nil && fn(C.GoString(termID), C.GoBytes(data, length)) {
		return 1
	}
	return 0
}

func init()                   { runtime.LockOSThread() }
func supportedPlatform() bool { return true }

func runPlatform(ctx context.Context, cfg Config) {
	cbMu.Lock()
	activeCfg = cfg
	cbMu.Unlock()

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				C.desktopQuit()
				return
			case <-ticker.C:
				if cfg.StatusText != nil {
					if s := cfg.StatusText(); s != "" {
						cs := C.CString(s)
						C.desktopUpdateStatus(cs)
						C.free(unsafe.Pointer(cs))
					}
				}
			}
		}
	}()

	cURL, cPrompt := C.CString(cfg.UIURL), C.CString(cfg.PromptText)
	defer C.free(unsafe.Pointer(cURL))
	defer C.free(unsafe.Pointer(cPrompt))

	bytesPtr := func(b []byte) unsafe.Pointer {
		if len(b) > 0 {
			return unsafe.Pointer(&b[0])
		}
		return nil
	}
	C.desktopInitAndRun(cURL, cPrompt, bytesPtr(appIconPNG), C.int(len(appIconPNG)), bytesPtr(trayIconPNG), C.int(len(trayIconPNG)))
}

func showWindowPlatform() { C.desktopShowWindow() }

func setThemePlatform(isDark bool) {
	if isDark {
		C.desktopSetTheme(1)
	} else {
		C.desktopSetTheme(0)
	}
}

func setLanguagePlatform(lang string) {
	lower := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case strings.HasPrefix(lower, "en"):
		C.desktopSetLanguage(1)
	case strings.HasPrefix(lower, "zh"):
		C.desktopSetLanguage(0)
	default:
		C.desktopSetLanguage(-1)
	}
}

func quitPlatform() { C.desktopQuit() }
