package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	pMessageBox       = user32.NewProc("MessageBoxW")
	pRegisterClass    = user32.NewProc("RegisterClassExW")
	pCreateWindow     = user32.NewProc("CreateWindowExW")
	pDefWindowProc    = user32.NewProc("DefWindowProcW")
	pGetMessage       = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessage  = user32.NewProc("DispatchMessageW")
	pLoadIcon         = user32.NewProc("LoadIconW")
	pCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	pAppendMenu       = user32.NewProc("AppendMenuW")
	pTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	pDestroyMenu      = user32.NewProc("DestroyMenu")
	pGetCursorPos     = user32.NewProc("GetCursorPos")
	pSetForeground    = user32.NewProc("SetForegroundWindow")
	pRegisterMessage  = user32.NewProc("RegisterWindowMessageW")
	pShellExecute     = shell32.NewProc("ShellExecuteW")
	pNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	pExecState        = kernel32.NewProc("SetThreadExecutionState")
	pLogicalDrives    = kernel32.NewProc("GetLogicalDrives")
	pVolumeInfo       = kernel32.NewProc("GetVolumeInformationW")
	pDriveType        = kernel32.NewProc("GetDriveTypeW")
	pRegSet           = advapi32.NewProc("RegSetKeyValueW")
	pRegDel           = advapi32.NewProc("RegDeleteKeyValueW")
	pRegGet           = advapi32.NewProc("RegGetValueW")
)

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr(s string) uintptr { return uintptr(unsafe.Pointer(u16(s))) }

func quiet(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

func openBrowser(url string) {
	pShellExecute.Call(0, ptr("open"), ptr(url), 0, 0, 1)
}

// keepAwake pone a cero el contador de reposo de Windows.
func keepAwake() { pExecState.Call(1) }

func alert(title, text string) { pMessageBox.Call(0, ptr(text), ptr(title), 0x30) }

const hkcu = 0x80000001
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostart() bool {
	r, _, _ := pRegGet.Call(hkcu, ptr(runKey), ptr("ByCine"), 2, 0, 0, 0)
	return r == 0
}

func setAutostart(on bool) error {
	if !on {
		if r, _, _ := pRegDel.Call(hkcu, ptr(runKey), ptr("ByCine")); r != 0 && r != 2 {
			return syscall.Errno(r)
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	v, _ := syscall.UTF16FromString(`"` + exe + `" --oculto`)
	if r, _, _ := pRegSet.Call(hkcu, ptr(runKey), ptr("ByCine"), 1, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2)); r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func dataDir() string {
	if d := os.Getenv("BYCINE_DATOS"); d != "" {
		return d
	}
	h, _ := os.UserCacheDir() // %LocalAppData%
	return filepath.Join(h, "ByCine")
}

// volumeID devuelve el número de serie del disco de una ruta como D:\Pelis; vacío si es de red.
func volumeID(path string) string {
	if len(path) < 2 || path[1] != ':' {
		return ""
	}
	root := path[:2] + `\`
	if t, _, _ := pDriveType.Call(ptr(root)); t != 2 && t != 3 { // extraíble o fijo
		return ""
	}
	var serial uint32
	if r, _, _ := pVolumeInfo.Call(ptr(root), 0, 0, uintptr(unsafe.Pointer(&serial)), 0, 0, 0, 0); r == 0 || serial == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(serial), 16)
}

func drives() []string {
	out := []string{}
	mask, _, _ := pLogicalDrives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<i) != 0 {
			out = append(out, string(rune('A'+i))+`:\`)
		}
	}
	return out
}

func roots() []Place {
	out := []Place{}
	if h, err := os.UserHomeDir(); err == nil {
		for _, x := range [][2]string{{"Vídeos", "Videos"}, {"Escritorio", "Desktop"}, {"Descargas", "Downloads"}, {"Documentos", "Documents"}} {
			p := filepath.Join(h, x[1])
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				out = append(out, Place{x[0], p})
			}
		}
	}
	mask, _, _ := pLogicalDrives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		p := string(rune('A'+i)) + `:\`
		if t, _, _ := pDriveType.Call(ptr(p)); t == 5 { // lector de discos
			continue
		}
		var lab [261]uint16
		name := "Disco " + p[:2]
		if r, _, _ := pVolumeInfo.Call(ptr(p), uintptr(unsafe.Pointer(&lab[0])), 261, 0, 0, 0, 0, 0); r != 0 {
			if s := syscall.UTF16ToString(lab[:]); s != "" {
				name = s + " (" + p[:2] + ")"
			}
		}
		out = append(out, Place{name, p})
	}
	return out
}

// ---------- Icono junto al reloj ----------

type wndClass struct {
	size, style           uint32
	proc                  uintptr
	clsExtra, wndExtra    int32
	inst, icon, cur, back uintptr
	menu, name            *uint16
	iconSm                uintptr
}

type notifyData struct {
	size             uint32
	_                uint32
	wnd              uintptr
	id, flags, msg   uint32
	_                uint32
	icon             uintptr
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	version          uint32
	infoTitle        [64]uint16
	infoFlags        uint32
	guid             [16]byte
	balloon          uintptr
}

type winMsg struct {
	wnd    uintptr
	msg    uint32
	_      uint32
	wp, lp uintptr
	time   uint32
	x, y   int32
	_      uint32
}

const (
	trayMsg   = 0x8001
	idOpen    = 1
	idAuto    = 2
	idQuit    = 3
	wmCommand = 0x0111
)

func runTray(url string, quit func()) {
	runtime.LockOSThread()
	inst, _, _ := pGetModuleHandle.Call(0)
	icon, _, _ := pLoadIcon.Call(inst, 1)
	if icon == 0 {
		icon, _, _ = pLoadIcon.Call(0, 32512)
	}
	var nd notifyData
	nd.size = uint32(unsafe.Sizeof(nd))
	nd.id, nd.flags, nd.msg, nd.icon = 1, 1|2|4, trayMsg, icon
	copy(nd.tip[:], syscall.StringToUTF16("ByCine está encendido"))
	reborn, _, _ := pRegisterMessage.Call(ptr("TaskbarCreated"))

	proc := syscall.NewCallback(func(wnd uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch {
		case msg == trayMsg && (lp&0xffff == 0x0202 || lp&0xffff == 0x0203): // clic izquierdo
			openBrowser(url)
			return 0
		case msg == trayMsg && lp&0xffff == 0x0205: // clic derecho
			menu, _, _ := pCreatePopupMenu.Call()
			chk := uintptr(0)
			if autostart() {
				chk = 8
			}
			pAppendMenu.Call(menu, 0, idOpen, ptr("Abrir ByCine"))
			pAppendMenu.Call(menu, chk, idAuto, ptr("Arrancar con Windows"))
			pAppendMenu.Call(menu, 0x800, 0, 0)
			pAppendMenu.Call(menu, 0, idQuit, ptr("Apagar ByCine"))
			var pt [2]int32
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
			pSetForeground.Call(wnd)
			pTrackPopupMenu.Call(menu, 0x20, uintptr(pt[0]), uintptr(pt[1]), 0, wnd, 0)
			pDestroyMenu.Call(menu)
			return 0
		case msg == wmCommand:
			switch wp & 0xffff {
			case idOpen:
				openBrowser(url)
			case idAuto:
				setAutostart(!autostart())
			case idQuit:
				pNotifyIcon.Call(2, uintptr(unsafe.Pointer(&nd)))
				quit()
			}
			return 0
		case msg == 0x0011: // Windows se apaga
			db.flush()
			return 1
		case reborn != 0 && msg == uint32(reborn): // el Explorador se ha reiniciado
			pNotifyIcon.Call(0, uintptr(unsafe.Pointer(&nd)))
			return 0
		}
		r, _, _ := pDefWindowProc.Call(wnd, uintptr(msg), wp, lp)
		return r
	})
	wc := wndClass{proc: proc, inst: inst, icon: icon, name: u16("ByCineBandeja")}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	wnd, _, _ := pCreateWindow.Call(0, ptr("ByCineBandeja"), ptr("ByCine"), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if wnd == 0 {
		select {}
	}
	nd.wnd = wnd
	pNotifyIcon.Call(0, uintptr(unsafe.Pointer(&nd)))
	var m winMsg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			select {}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
