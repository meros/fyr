//go:build linux && cgo

package main

import "C"

import (
	"unsafe"

	"github.com/meros/fyr/internal/desktop"
)

// openQuick shows quick entry; only the owner's press calls it (its key, the
// tray, a second start with -quick). The window opens with what the app holds
// already, and the projects follow.
func (a *app) openQuick(token string) {
	a.mu.Lock()
	w := a.waiting
	a.mu.Unlock()
	quickOpen(token, a.dark.Load(), w.Rows)
	go func() {
		a.dark.Store(desktop.PrefersDark()) // for the next opening
	}()
	go func() {
		if err := a.quick.Refresh(); err != nil {
			quickSay(err.Error())
			return
		}
		quickProjects(a.quick.Projects(), a.quick.Project())
	}()
}

//export goQuick
func goQuick(token *C.char) { the.openQuick(C.GoString(token)) }

//export goQuickText
func goQuickText(t *C.char) { the.quick.SetText(C.GoString(t)) }

//export goQuickImage
func goQuickImage(b *C.char, n C.int) {
	if err := the.quick.AddImage(C.GoBytes(unsafe.Pointer(b), n)); err != nil {
		quickSay(err.Error())
	}
	quickPictures(the.quick.Images())
}

//export goQuickClearImages
func goQuickClearImages() {
	the.quick.ClearImages()
	quickPictures(0)
}

//export goQuickChoose
func goQuickChoose(ref *C.char) { the.quick.Choose(C.GoString(ref)) }

//export goQuickSend
func goQuickSend() {
	quickBusy()
	go func() {
		if err := the.quick.Send(); err != nil {
			quickFail(err.Error())
			return
		}
		quickPictures(0)
		quickDone()
	}()
}

//export goQuickRow
func goQuickRow(path *C.char) { the.openPath(C.GoString(path)) }

//export goQuickLost
func goQuickLost(why *C.char) {
	go the.notes.Show(desktop.Notice{Title: "The thread did not start", Body: C.GoString(why) + " Your text is kept in quick entry."})
}

//export goActivationToken
func goActivationToken(token *C.char) { the.win.ActivationToken(C.GoString(token)) }
