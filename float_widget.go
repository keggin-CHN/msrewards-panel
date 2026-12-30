package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wsPopup         = 0x80000000
	wsVisible       = 0x10000000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	swShow          = 5
	swHide          = 0
	wmDestroy       = 0x0002
	wmPaint         = 0x000F
	wmCommand       = 0x0111
	wmLButtonDown   = 0x0201
	wmClose         = 0x0010
	wmLButtonUp     = 0x0202
	wmMouseMove     = 0x0200
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmRefreshWidget = wmApp + 2

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002
	nifMsg    = 0x00000001
	nifIcon   = 0x00000002
	nifTip    = 0x00000004

	mfString    = 0x0000
	mfSeparator = 0x0800
	tpmRightBtn = 0x0002
	tpmBottom   = 0x0020

	menuOpenConsole = 1001
	menuRunNow      = 1002
	menuOpenCDP     = 1003
	menuToggleShow  = 1004
	menuExit        = 1005

	idcHand        = 32649
	imageIcon      = 1
	lrLoadFromFile = 0x0010
	spiGetWorkArea = 0x0030
	dtLeft         = 0x0000
	dtCenter       = 0x0001
	dtVCenter      = 0x0004
	dtSingleLine   = 0x0020
	transparent    = 1

	// BGR COLORREF values matching editorial palette
	clrPaper   = 0x00F6F8F9 // #f9f8f6
	clrInk     = 0x001C1C1C // #1c1c1c
	clrMauve   = 0x00706D81 // #816d70
	clrGraph   = 0x0080726B // #6b7280
	clrDivider = 0x00DCDEDF // ink/12 on paper
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	procSetProcessDPIAware   = user32.NewProc("SetProcessDPIAware")
	procGetDpiForSystem      = user32.NewProc("GetDpiForSystem")
	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procShowWindow           = user32.NewProc("ShowWindow")
	procUpdateWindow         = user32.NewProc("UpdateWindow")
	procInvalidateRect       = user32.NewProc("InvalidateRect")
	procBeginPaint           = user32.NewProc("BeginPaint")
	procEndPaint             = user32.NewProc("EndPaint")
	procFillRect             = user32.NewProc("FillRect")
	procFrameRect            = user32.NewProc("FrameRect")
	procDrawTextW            = user32.NewProc("DrawTextW")
	procLoadCursorW          = user32.NewProc("LoadCursorW")
	procLoadIconW            = user32.NewProc("LoadIconW")
	procLoadImageW           = user32.NewProc("LoadImageW")
	procSetCapture           = user32.NewProc("SetCapture")
	procReleaseCapture       = user32.NewProc("ReleaseCapture")
	procGetCursorPos         = user32.NewProc("GetCursorPos")
	procGetWindowRect        = user32.NewProc("GetWindowRect")
	procSetWindowPos         = user32.NewProc("SetWindowPos")
	procSystemParametersInfo = user32.NewProc("SystemParametersInfoW")
	procCreatePopupMenu      = user32.NewProc("CreatePopupMenu")
	procAppendMenuW          = user32.NewProc("AppendMenuW")
	procTrackPopupMenu       = user32.NewProc("TrackPopupMenu")
	procDestroyMenu          = user32.NewProc("DestroyMenu")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procRegisterWindowMsgW   = user32.NewProc("RegisterWindowMessageW")

	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procSetTextColor     = gdi32.NewProc("SetTextColor")

	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     syscall.Handle
	HIcon         syscall.Handle
	HCursor       syscall.Handle
	HbrBackground syscall.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       syscall.Handle
}

type msgW struct {
	HWnd    syscall.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type paintStruct struct {
	Hdc         syscall.Handle
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             syscall.Handle
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            syscall.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     syscall.Handle
}

type widgetPrefs struct {
	X            *int `json:"x,omitempty"`
	Y            *int `json:"y,omitempty"`
	Hidden       bool `json:"hidden,omitempty"`
	PausedByExit bool `json:"pausedByExit,omitempty"`
}

type widgetState struct {
	mu      sync.Mutex
	app     *App
	hwnd    syscall.Handle
	hIcon   syscall.Handle
	nid     notifyIconDataW
	dpi     int32
	w       int32
	h       int32
	prefs   widgetPrefs
	running bool
	label   string
	url     string

	dragging   bool
	exiting    bool
	dragMoved  bool
	dragStartX int32
	dragStartY int32
	winStartX  int32
	winStartY  int32

	taskbarCreatedMsg uint32
	serifFont         syscall.Handle
	sansFont          syscall.Handle
}

var gw *widgetState

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func makeIntResource(id uint16) uintptr {
	return uintptr(id)
}

func widgetPrefsPath(baseDir string) string {
	return filepath.Join(baseDir, "panel", "widget-pos.json")
}

func loadWidgetPrefs(baseDir string) widgetPrefs {
	var p widgetPrefs
	if b, err := os.ReadFile(widgetPrefsPath(baseDir)); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

func saveWidgetPrefs(baseDir string, p widgetPrefs) {
	if b, err := json.MarshalIndent(p, "", "  "); err == nil {
		_ = writeFileAtomic(widgetPrefsPath(baseDir), b)
	}
}

func (ws *widgetState) scale(px int32) int32 {
	if ws.dpi <= 0 {
		return px
	}
	return (px * ws.dpi) / 96
}

func (ws *widgetState) refreshData() {
	runs := loadAllRuns(ws.app.baseDir)
	pts := 0
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].InitialPoints > 0 {
			pts = runs[i].InitialPoints
			break
		}
	}
	h := getHealth(ws.app.baseDir, false)
	isRun := h.Task.State == "Running"
	lbl := "控制台"
	if isRun {
		lbl = "运行中"
	} else if pts > 0 {
		lbl = formatComma(pts)
	}
	ws.mu.Lock()
	ws.running = isRun
	ws.label = lbl
	ws.mu.Unlock()
	if ws.hwnd != 0 {
		_, _, _ = procPostMessageW.Call(uintptr(ws.hwnd), wmRefreshWidget, 0, 0)
	}
}

func formatComma(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	out := make([]byte, 0, len(s)+len(s)/3)
	rem := len(s) % 3
	if rem > 0 {
		out = append(out, s[:rem]...)
		if rem < len(s) {
			out = append(out, ',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		out = append(out, s[i:i+3]...)
		if i+3 < len(s) {
			out = append(out, ',')
		}
	}
	return string(out)
}

func (ws *widgetState) addTray() {
	ws.nid = notifyIconDataW{
		HWnd:             ws.hwnd,
		UID:              1,
		UFlags:           nifMsg | nifIcon | nifTip,
		UCallbackMessage: wmTrayCallback,
		HIcon:            ws.hIcon,
	}
	ws.nid.CbSize = uint32(unsafe.Sizeof(ws.nid))
	tip, _ := syscall.UTF16FromString("Microsoft Rewards 控制台 (127.0.0.1:" + ws.app.port + ")")
	copy(ws.nid.SzTip[:], tip)
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&ws.nid)))
}

func (ws *widgetState) removeTray() {
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&ws.nid)))
}

func (ws *widgetState) showContextMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	toggleLabel := "隐藏悬浮窗"
	if ws.prefs.Hidden {
		toggleLabel = "显示悬浮窗"
	}
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuOpenConsole, uintptr(unsafe.Pointer(u16("打开控制台"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuRunNow, uintptr(unsafe.Pointer(u16("立即运行一轮"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuOpenCDP, uintptr(unsafe.Pointer(u16("打开 CDP 浏览器"))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuToggleShow, uintptr(unsafe.Pointer(u16(toggleLabel))))
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, menuExit, uintptr(unsafe.Pointer(u16("全部退出"))))

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(uintptr(ws.hwnd))
	_, _, _ = procTrackPopupMenu.Call(hMenu, tpmRightBtn|tpmBottom, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(ws.hwnd), 0)
}

func (ws *widgetState) paint(hwnd syscall.Handle) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))

	rc := rect{0, 0, ws.w, ws.h}
	brPaper, _, _ := procCreateSolidBrush.Call(clrPaper)
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), brPaper)
	_, _, _ = procDeleteObject.Call(brPaper)

	// Outer 1px crisp ink border
	brInk, _, _ := procCreateSolidBrush.Call(clrInk)
	_, _, _ = procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), brInk)

	// Left 3px status stripe (mauve when running, ink when idle)
	ws.mu.Lock()
	isRun := ws.running
	lbl := ws.label
	ws.mu.Unlock()

	stripeClr := uintptr(clrInk)
	if isRun {
		stripeClr = clrMauve
	}
	brStripe, _, _ := procCreateSolidBrush.Call(stripeClr)
	stripeRc := rect{0, 0, ws.scale(4), ws.h}
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&stripeRc)), brStripe)
	_, _, _ = procDeleteObject.Call(brStripe)

	// Subtle 1px divider between serif 'R' and readout
	divX := ws.scale(38)
	brDiv, _, _ := procCreateSolidBrush.Call(clrDivider)
	divRc := rect{divX, ws.scale(8), divX + 1, ws.h - ws.scale(8)}
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&divRc)), brDiv)
	_, _, _ = procDeleteObject.Call(brDiv)
	_, _, _ = procDeleteObject.Call(brInk)

	_, _, _ = procSetBkMode.Call(hdc, transparent)

	// Serif monogram 'R'
	oldF, _, _ := procSelectObject.Call(hdc, uintptr(ws.serifFont))
	_, _, _ = procSetTextColor.Call(hdc, clrInk)
	rRc := rect{ws.scale(4), 0, divX, ws.h}
	rTxt, _ := syscall.UTF16FromString("R")
	_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&rTxt[0])), uintptr(len(rTxt)-1), uintptr(unsafe.Pointer(&rRc)), dtCenter|dtVCenter|dtSingleLine)

	// Readout (points or 运行中)
	_, _, _ = procSelectObject.Call(hdc, uintptr(ws.sansFont))
	if isRun {
		_, _, _ = procSetTextColor.Call(hdc, clrMauve)
	} else {
		_, _, _ = procSetTextColor.Call(hdc, clrInk)
	}
	tRc := rect{divX + ws.scale(9), 0, ws.w - ws.scale(6), ws.h}
	tTxt, _ := syscall.UTF16FromString(lbl)
	_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&tTxt[0])), uintptr(len(tTxt)-1), uintptr(unsafe.Pointer(&tRc)), dtLeft|dtVCenter|dtSingleLine)
	_, _, _ = procSelectObject.Call(hdc, oldF)
}

func widgetWndProc(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	ws := gw
	if ws != nil && msg == ws.taskbarCreatedMsg && ws.taskbarCreatedMsg != 0 {
		ws.addTray()
		return 0
	}
	switch msg {
	case wmPaint:
		if ws != nil {
			ws.paint(hwnd)
		}
		return 0
	case wmRefreshWidget:
		_, _, _ = procInvalidateRect.Call(uintptr(hwnd), 0, 0)
		return 0
	case wmLButtonDown:
		if ws != nil {
			var pt point
			var wr rect
			_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
			_, _, _ = procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&wr)))
			ws.dragging = true
			ws.dragMoved = false
			ws.dragStartX = pt.X
			ws.dragStartY = pt.Y
			ws.winStartX = wr.Left
			ws.winStartY = wr.Top
			_, _, _ = procSetCapture.Call(uintptr(hwnd))
		}
		return 0
	case wmMouseMove:
		if ws != nil && ws.dragging {
			var pt point
			_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
			dx := pt.X - ws.dragStartX
			dy := pt.Y - ws.dragStartY
			if dx < -5 || dx > 5 || dy < -5 || dy > 5 {
				ws.dragMoved = true
			}
			if ws.dragMoved {
				_, _, _ = procSetWindowPos.Call(uintptr(hwnd), 0, uintptr(ws.winStartX+dx), uintptr(ws.winStartY+dy), 0, 0, 0x0001|0x0004)
			}
		}
		return 0
	case wmLButtonUp:
		if ws != nil && ws.dragging {
			_, _, _ = procReleaseCapture.Call()
			ws.dragging = false
			if ws.dragMoved {
				var wr rect
				_, _, _ = procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&wr)))
				x, y := int(wr.Left), int(wr.Top)
				ws.prefs.X = &x
				ws.prefs.Y = &y
				saveWidgetPrefs(ws.app.baseDir, ws.prefs)
			} else {
				openBrowser(ws.url)
			}
		}
		return 0
	case wmRButtonUp, wmContextMenu:
		if ws != nil {
			ws.showContextMenu()
		}
		return 0
	case wmTrayCallback:
		if ws != nil {
			switch lParam & 0xFFFF {
			case wmLButtonUp:
				openBrowser(ws.url)
			case wmRButtonUp:
				ws.showContextMenu()
			}
		}
		return 0
	case wmCommand:
		if ws != nil {
			switch wParam & 0xFFFF {
			case menuOpenConsole:
				openBrowser(ws.url)
			case menuRunNow:
				go func() {
					_ = actionRunNow()
					ws.refreshData()
				}()
			case menuOpenCDP:
				go func() { _, _ = actionOpenCDPEdge(ws.app.baseDir) }()
			case menuToggleShow:
				ws.prefs.Hidden = !ws.prefs.Hidden
				saveWidgetPrefs(ws.app.baseDir, ws.prefs)
				if ws.prefs.Hidden {
					_, _, _ = procShowWindow.Call(uintptr(hwnd), swHide)
				} else {
					_, _, _ = procShowWindow.Call(uintptr(hwnd), swShow)
				}
			case menuExit:
				if ws.exiting {
					return 0
				}
				ws.exiting = true
				ws.removeTray()
				_, _, _ = procShowWindow.Call(uintptr(hwnd), swHide)
				go func() {
					paused := actionExitAll(ws.app.baseDir)
					ws.mu.Lock()
					ws.prefs.PausedByExit = paused
					p := ws.prefs
					ws.mu.Unlock()
					saveWidgetPrefs(ws.app.baseDir, p)
					_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
				}()
			}
		}
		return 0
	case wmDestroy:
		if ws != nil {
			ws.removeTray()
		}
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return ret
}

func runWidgetLoop(app *App, urlStr string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	_, _, _ = procSetProcessDPIAware.Call()
	dpi := int32(96)
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d > 0 {
			dpi = int32(d)
		}
	}

	hInstRaw, _, _ := procGetModuleHandleW.Call(0)
	hInst := syscall.Handle(hInstRaw)

	// Load embedded icon resource #1 (from rsrc_windows_amd64.syso), fallback to .ico file
	hIconRaw, _, _ := procLoadIconW.Call(uintptr(hInst), makeIntResource(1))
	if hIconRaw == 0 {
		icoPath := filepath.Join(app.baseDir, "panel", "msrewards-panel.ico")
		hIconRaw, _, _ = procLoadImageW.Call(0, uintptr(unsafe.Pointer(u16(icoPath))), imageIcon, 32, 32, lrLoadFromFile)
	}
	hCursorRaw, _, _ := procLoadCursorW.Call(0, idcHand)

	ws := &widgetState{
		app:   app,
		hIcon: syscall.Handle(hIconRaw),
		dpi:   dpi,
		prefs: loadWidgetPrefs(app.baseDir),
		label: "控制台",
		url:   urlStr,
	}
	ws.w = ws.scale(128)
	ws.h = ws.scale(40)

	tbc, _, _ := procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	ws.taskbarCreatedMsg = uint32(tbc)

	sf, _, _ := procCreateFontW.Call(uintptr(-ws.scale(20)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Georgia"))))
	ws.serifFont = syscall.Handle(sf)
	nf, _, _ := procCreateFontW.Call(uintptr(-ws.scale(13)), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
	ws.sansFont = syscall.Handle(nf)
	defer func() {
		if ws.serifFont != 0 {
			_, _, _ = procDeleteObject.Call(uintptr(ws.serifFont))
		}
		if ws.sansFont != 0 {
			_, _, _ = procDeleteObject.Call(uintptr(ws.sansFont))
		}
	}()

	gw = ws

	className := u16("MSRewardsFloatWidget")
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(widgetWndProc),
		HInstance:     hInst,
		HIcon:         ws.hIcon,
		HCursor:       syscall.Handle(hCursorRaw),
		LpszClassName: className,
		HIconSm:       ws.hIcon,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	// Default position: bottom-right corner above taskbar
	var wa rect
	_, _, _ = procSystemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0)
	posX := wa.Right - ws.w - ws.scale(24)
	posY := wa.Bottom - ws.h - ws.scale(24)
	if ws.prefs.X != nil && ws.prefs.Y != nil {
		// Clamp inside visible work area bounds
		tx, ty := int32(*ws.prefs.X), int32(*ws.prefs.Y)
		if tx >= wa.Left-ws.w/2 && tx <= wa.Right-ws.w/2 && ty >= wa.Top && ty <= wa.Bottom-ws.h/2 {
			posX, posY = tx, ty
		}
	}

	style := uintptr(wsPopup)
	if !ws.prefs.Hidden {
		style |= wsVisible
	}
	hwndRaw, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(u16("Microsoft Rewards"))),
		style,
		uintptr(posX), uintptr(posY), uintptr(ws.w), uintptr(ws.h),
		0, 0, uintptr(hInst), 0,
	)
	if hwndRaw == 0 {
		return
	}
	ws.hwnd = syscall.Handle(hwndRaw)
	if !ws.prefs.Hidden {
		_, _, _ = procShowWindow.Call(hwndRaw, swShow)
		_, _, _ = procUpdateWindow.Call(hwndRaw)
	}
	ws.addTray()
	defer ws.removeTray()

	// Resume scheduled task if the previous full exit paused it (preserves manual pauses)
	if ws.prefs.PausedByExit {
		go func() {
			ws.mu.Lock()
			ws.prefs.PausedByExit = false
			p := ws.prefs
			ws.mu.Unlock()
			saveWidgetPrefs(ws.app.baseDir, p)
			_ = actionToggleSchedule(true)
			ws.refreshData()
		}()
	}

	// Periodically refresh points readout & running status stripe
	go func() {
		ws.refreshData()
		for {
			runtime.Gosched()
			select {
			case <-newTickerChan(10):
				ws.refreshData()
			}
		}
	}()

	var m msgW
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
