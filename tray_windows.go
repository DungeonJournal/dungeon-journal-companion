//go:build windows

package main

// The app's icon next to the clock (the notification area), so players can
// see it is running. Click it to open the app's page; right-click for Open,
// Pause/Resume and Quit. Plain Windows calls, no extra libraries.

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClassEx         = user32.NewProc("RegisterClassExW")
	pCreateWindowEx          = user32.NewProc("CreateWindowExW")
	pDefWindowProc           = user32.NewProc("DefWindowProcW")
	pGetMessage              = user32.NewProc("GetMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessage         = user32.NewProc("DispatchMessageW")
	pRegisterWindowMessage   = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	pAppendMenu              = user32.NewProc("AppendMenuW")
	pSetMenuDefaultItem      = user32.NewProc("SetMenuDefaultItem")
	pTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	pDestroyMenu             = user32.NewProc("DestroyMenu")
	pSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	pPostMessage             = user32.NewProc("PostMessageW")
	pGetCursorPos            = user32.NewProc("GetCursorPos")
	pLoadImage               = user32.NewProc("LoadImageW")
	pGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	pShellNotifyIcon         = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandle         = kernel32.NewProc("GetModuleHandleW")
	pGetUserDefaultUILanguge = kernel32.NewProc("GetUserDefaultUILanguage")
)

const (
	wmNull         = 0x0000
	wmCommand      = 0x0111
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmContextMenu  = 0x007B
	wmTray         = 0x8000 + 1 // WM_APP + 1
	nimAdd         = 0
	nimModify      = 1
	nimDelete      = 2
	nifMessage     = 0x1
	nifIcon        = 0x2
	nifTip         = 0x4
	mfString       = 0x0
	mfSeparator    = 0x800
	tpmRightButton = 0x2
	tpmReturnCmd   = 0x100
	tpmNoNotify    = 0x80
	imageIcon      = 1
	smCxSmIcon     = 49
	smCySmIcon     = 50

	cmdOpen  = 1
	cmdPause = 2
	cmdQuit  = 3
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

// The struct must be exactly NOTIFYICONDATAW's size on 64-bit Windows (976).
var _ [976 - unsafe.Sizeof(notifyIconData{})]byte
var _ [unsafe.Sizeof(notifyIconData{}) - 976]byte

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type point struct{ X, Y int32 }

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

type trayIcon struct {
	mu      sync.Mutex
	app     *App
	hwnd    uintptr
	icon    uintptr
	added   bool
	created uint32 // "TaskbarCreated": Explorer restarted, add the icon again
	words   trayWords
	tip     string
}

var tray *trayIcon

// startTray shows the icon and runs its window messages on their own thread.
func startTray(a *App) {
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		t := &trayIcon{app: a, words: trayLanguage()}
		if err := t.create(); err != nil {
			logf("tray icon: %v", err)
			close(ready)
			return
		}
		tray = t
		close(ready)
		var m msg
		for {
			r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	<-ready
}

func (t *trayIcon) create() error {
	inst, _, _ := pGetModuleHandle.Call(0)
	class, _ := syscall.UTF16PtrFromString("DungeonJournalCompanionTray")
	wc := wndClassEx{
		LpfnWndProc:   syscall.NewCallback(t.wndProc),
		HInstance:     inst,
		LpszClassName: class,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("register window: %v", err)
	}
	title, _ := syscall.UTF16PtrFromString("Dungeon Journal Companion")
	hwnd, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		return fmt.Errorf("create window: %v", err)
	}
	t.hwnd = hwnd
	name, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(name)))
	t.created = uint32(r)
	cx, _, _ := pGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := pGetSystemMetrics.Call(smCySmIcon)
	t.icon, _, _ = pLoadImage.Call(inst, 1, imageIcon, cx, cy, 0) // the app's own icon (resource 1)
	return t.show(nimAdd)
}

func (t *trayIcon) data() notifyIconData {
	d := notifyIconData{HWnd: t.hwnd, UID: 1, UFlags: nifMessage | nifIcon | nifTip, UCallbackMessage: wmTray, HIcon: t.icon}
	d.CbSize = uint32(unsafe.Sizeof(d))
	return d
}

func (t *trayIcon) show(action uintptr) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := t.data()
	s := t.app.status()
	state := t.words.running
	if s.Paused {
		state = t.words.paused
	}
	text := fmt.Sprintf("Dungeon Journal Companion – %s · %s: %d", state, t.words.sent, s.TotalSent)
	if action == nimModify && text == t.tip {
		return nil // nothing changed
	}
	tip, _ := syscall.UTF16FromString(text)
	copy(d.SzTip[:len(d.SzTip)-1], tip)
	r, _, err := pShellNotifyIcon.Call(action, uintptr(unsafe.Pointer(&d)))
	if r == 0 {
		return fmt.Errorf("show icon: %v", err)
	}
	if action == nimAdd {
		t.added = true
	}
	t.tip = text
	return nil
}

func (t *trayIcon) wndProc(hwnd, message, wparam, lparam uintptr) uintptr {
	switch {
	case message == wmTray:
		switch lparam & 0xffff {
		case wmLButtonUp:
			openURL(uiURL)
		case wmRButtonUp, wmContextMenu:
			t.menu()
		}
		return 0
	case t.created != 0 && uint32(message) == t.created:
		_ = t.show(nimAdd)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wparam, lparam)
	return r
}

func (t *trayIcon) menu() {
	m, _, _ := pCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	item := func(id uintptr, text string) {
		p, _ := syscall.UTF16PtrFromString(text)
		pAppendMenu.Call(m, mfString, id, uintptr(unsafe.Pointer(p)))
	}
	item(cmdOpen, t.words.open)
	if t.app.status().Paused {
		item(cmdPause, t.words.resume)
	} else {
		item(cmdPause, t.words.pause)
	}
	pAppendMenu.Call(m, mfSeparator, 0, 0)
	item(cmdQuit, t.words.quit)
	pSetMenuDefaultItem.Call(m, cmdOpen, 0)

	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(t.hwnd) // so the menu closes when clicking elsewhere
	cmd, _, _ := pTrackPopupMenu.Call(m, tpmRightButton|tpmReturnCmd|tpmNoNotify, uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	pPostMessage.Call(t.hwnd, wmNull, 0, 0)
	switch cmd {
	case cmdOpen:
		openURL(uiURL)
	case cmdPause:
		t.app.setPaused(!t.app.status().Paused)
	case cmdQuit:
		logf("stopped from the tray icon")
		exitApp()
	}
}

// updateTray refreshes the icon's tooltip (running/paused, records sent).
func updateTray() {
	if t := tray; t != nil && t.added {
		_ = t.show(nimModify)
	}
}

// removeTray takes the icon away before the app quits, so no dead icon stays.
func removeTray() {
	if t := tray; t != nil && t.added {
		t.mu.Lock()
		d := t.data()
		pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
		t.added = false
		t.mu.Unlock()
	}
}

type trayWords struct{ open, pause, resume, quit, running, paused, sent string }

// trayLanguage picks the menu's words from Windows' display language.
func trayLanguage() trayWords {
	id, _, _ := pGetUserDefaultUILanguge.Call()
	const app = "Dungeon Journal Companion"
	switch lang := id & 0x3ff; lang {
	case 0x07:
		return trayWords{app + " öffnen", "Pausieren", "Fortsetzen", "App beenden", "Läuft", "Pausiert", "Gesendete Einträge"}
	case 0x0C:
		return trayWords{"Ouvrir " + app, "Pause", "Reprendre", "Quitter l'application", "En marche", "En pause", "Entrées envoyées"}
	case 0x0A:
		return trayWords{"Abrir " + app, "Pausar", "Reanudar", "Cerrar la aplicación", "Funcionando", "En pausa", "Registros enviados"}
	case 0x10:
		return trayWords{"Apri " + app, "Pausa", "Riprendi", "Chiudi l'app", "In esecuzione", "In pausa", "Voci inviate"}
	case 0x16:
		return trayWords{"Abrir " + app, "Pausar", "Retomar", "Fechar o aplicativo", "Em execução", "Pausado", "Registros enviados"}
	case 0x19:
		return trayWords{"Открыть " + app, "Пауза", "Продолжить", "Закрыть приложение", "Работает", "Пауза", "Отправлено записей"}
	case 0x12:
		return trayWords{app + " 열기", "일시 중지", "다시 시작", "앱 종료", "실행 중", "일시 중지됨", "전송된 기록"}
	case 0x04:
		if id == 0x0804 || id == 0x1004 { // China, Singapore
			return trayWords{"打开 " + app, "暂停", "继续", "退出应用", "运行中", "已暂停", "已发送记录"}
		}
		return trayWords{"開啟 " + app, "暫停", "繼續", "結束應用程式", "執行中", "已暫停", "已傳送記錄"}
	}
	return trayWords{"Open " + app, "Pause", "Resume", "Quit the app", "Running", "Paused", "Records sent"}
}
