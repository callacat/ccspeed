//go:build windows

// 纯 Win32 系统托盘：Shell_NotifyIconW + user32 消息循环，标准库 syscall 直接调，
// 不加 cgo（保持 CGO_ENABLED=0 纯静态交叉编译），也不引入第三方模块。
//
// 只在不带控制台的进程里启用（-H=windowsgui 编出来的 gui 版）：GetConsoleWindow()==0。
// 控制台版照旧用 CMD 窗口看日志/关进程，不重复起托盘。
package main

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"runtime"
	"syscall"
	"unsafe"
)

//go:embed assets/ccspeed.ico
var trayIconData []byte

const (
	wmDestroy       = 0x0002
	wmCommand       = 0x0111
	wmApp           = 0x8000
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	cmdOpenConsole = 1
	cmdCopySocks   = 2
	cmdQuit        = 3

	nimAdd     = 0
	nimDelete  = 2
	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4
	wmTrayIcon = wmApp + 1

	tpmReturnCmd   = 0x0100
	tpmRightButton = 0x0002
	mfSeparator    = 0x0800
	mfString       = 0x0000

	cfUnicodeText = 13
	gmemMoveable  = 0x0042
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procOpenClipboard            = user32.NewProc("OpenClipboard")
	procEmptyClipboard           = user32.NewProc("EmptyClipboard")
	procSetClipboardData         = user32.NewProc("SetClipboardData")
	procCloseClipboard           = user32.NewProc("CloseClipboard")
	procGetConsoleWindow         = kernel32.NewProc("GetConsoleWindow")
	procGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc              = kernel32.NewProc("GlobalAlloc")
	procGlobalLock               = kernel32.NewProc("GlobalLock")
	procGlobalUnlock             = kernel32.NewProc("GlobalUnlock")
	procRtlMoveMemory            = kernel32.NewProc("RtlMoveMemory")
	procShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

// 字段顺序/对齐与 Win64 的 NOTIFYICONDATAW 一致（sizeof = 976）。
type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type trayPoint struct{ x, y int32 }

type msgW struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       trayPoint
	lPrivate uint32
}

var (
	trayNID           notifyIconDataW
	taskbarCreatedMsg uint32
)

// startTrayIfGUI 只在没有控制台的进程里起托盘（gui 版）；控制台版直接返回。
func startTrayIfGUI() {
	h, _, _ := procGetConsoleWindow.Call()
	if h != 0 {
		log.Printf("tray: console attached (hwnd=%#x), tray disabled", h)
		return
	}
	log.Printf("tray: no console, starting tray")
	go runTray()
}

func runTray() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className := mustUTF16("ccspeedTrayWnd")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		log.Printf("tray: RegisterClassEx failed: %v", err)
		return
	}
	// 不可见窗口只用来收托盘回调消息。
	hwnd, _, err := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(mustUTF16("ccspeed"))),
		0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		log.Printf("tray: CreateWindowEx failed: %v", err)
		return
	}
	if r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(mustUTF16("TaskbarCreated")))); r != 0 {
		taskbarCreatedMsg = uint32(r)
	}
	log.Printf("tray: window created hwnd=%#x", hwnd)
	if err := addTrayIcon(hwnd); err != nil {
		log.Printf("tray: Shell_NotifyIcon add failed: %v", err)
	} else {
		log.Printf("tray: icon added")
	}
	var m msgW
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	log.Printf("tray: message loop exited")
}

func addTrayIcon(hwnd uintptr) error {
	trayNID = notifyIconDataW{
		hWnd:             hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayIcon,
		hIcon:            trayIconHandle(),
	}
	trayNID.cbSize = uint32(unsafe.Sizeof(trayNID))
	copy(trayNID.szTip[:], syscall.StringToUTF16("CC 加速器"))
	if trayNID.hIcon == 0 {
		return errors.New("CreateIconFromResourceEx returned 0")
	}
	r, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&trayNID)))
	if r == 0 {
		if e, ok := err.(syscall.Errno); ok && e == 0 {
			return errors.New("Shell_NotifyIconW(NIM_ADD) returned FALSE")
		}
		return err
	}
	return nil
}

// trayIconHandle 从内嵌 .ico 里挑面积最大的一帧，按资源格式交给 user32 建 HICON。
func trayIconHandle() uintptr {
	data := trayIconData
	if len(data) < 6 {
		return 0
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	bestOff, bestLen, bestArea := 0, 0, -1
	for i := 0; i < count; i++ {
		e := 6 + 16*i
		if len(data) < e+16 {
			break
		}
		w, h := int(data[e]), int(data[e+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		size := int(binary.LittleEndian.Uint32(data[e+8 : e+12]))
		off := int(binary.LittleEndian.Uint32(data[e+12 : e+16]))
		if off < 0 || size <= 0 || off+size > len(data) {
			continue
		}
		if w*h > bestArea {
			bestArea, bestOff, bestLen = w*h, off, size
		}
	}
	if bestLen == 0 {
		return 0
	}
	h, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&data[bestOff])), uintptr(bestLen), 1, 0x00030000, 0, 0, 0)
	return h
}

func trayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case wmTrayIcon:
		switch uint32(lParam) & 0xffff {
		case wmLButtonDblClk:
			trayOpenConsole()
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	case wmCommand:
		doTrayCommand(hwnd, wParam&0xffff)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	if taskbarCreatedMsg != 0 && uint32(msg) == taskbarCreatedMsg {
		// explorer.exe 重启后托盘区会被清空，重新挂一次。
		if err := addTrayIcon(hwnd); err != nil {
			log.Printf("tray: re-add after TaskbarCreated failed: %v", err)
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func showTrayMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	appendMenuItem(menu, cmdOpenConsole, "打开控制台")
	appendMenuItem(menu, cmdCopySocks, "复制 SOCKS5 地址")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	appendMenuItem(menu, cmdQuit, "退出")

	var pt trayPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// 不先抢前台，点菜单外部时菜单不会收起（Win32 托盘的经典坑）。
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu,
		tpmReturnCmd|tpmRightButton, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, 0 /* WM_NULL */, 0, 0)
	doTrayCommand(hwnd, cmd)
}

func appendMenuItem(menu, id uintptr, text string) {
	procAppendMenuW.Call(menu, mfString, id, uintptr(unsafe.Pointer(mustUTF16(text))))
}

func doTrayCommand(hwnd, cmd uintptr) {
	switch cmd {
	case cmdOpenConsole:
		trayOpenConsole()
	case cmdCopySocks:
		trayCopySocks()
	case cmdQuit:
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&trayNID)))
		log.Printf("tray: quit requested")
		quitApp()
	}
}

func trayOpenConsole() {
	u := webURL()
	if u == "" {
		log.Printf("tray: web console disabled (-web empty)")
		return
	}
	openBrowser(u)
}

func trayCopySocks() {
	addr := listenAddr()
	if err := writeClipboard(addr); err != nil {
		log.Printf("tray: clipboard failed: %v", err)
		return
	}
	log.Printf("tray: copied socks address %s", addr)
}

func writeClipboard(s string) error {
	u := syscall.StringToUTF16(s) // 末尾带 NUL
	size := uintptr(len(u) * 2)
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return errors.New("GlobalAlloc failed")
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return errors.New("GlobalLock failed")
	}
	// 用 RtlMoveMemory 往锁定的全局内存里拷贝，避免 uintptr→unsafe.Pointer 转回（go vet 会拦）。
	procRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&u[0])), size)
	procGlobalUnlock.Call(h)

	if r, _, _ := procOpenClipboard.Call(0); r == 0 {
		return errors.New("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return errors.New("EmptyClipboard failed")
	}
	// 成功后内存所有权归剪贴板，不能再 GlobalFree。
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		return errors.New("SetClipboardData failed")
	}
	return nil
}

func mustUTF16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(fmt.Sprintf("UTF16PtrFromString(%q): %v", s, err))
	}
	return p
}
