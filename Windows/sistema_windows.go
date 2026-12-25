package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	pCreaVoc = shell32.NewProc("SHCreateItemFromParsingName")
	pCoCrea  = ole32.NewProc("CoCreateInstance")
	pGetObj  = gdi32.NewProc("GetObjectW")
	pDIBits  = gdi32.NewProc("GetDIBits")
	pDelObj  = gdi32.NewProc("DeleteObject")
	pGetDC   = user32.NewProc("GetDC")
	pRelDC   = user32.NewProc("ReleaseDC")
	pOwner   = user32.NewProc("GetWindow")
	pIconic  = user32.NewProc("IsIconic")
	pShow    = user32.NewProc("ShowWindow")
	pFront   = user32.NewProc("SetForegroundWindow")
	pTitolo  = user32.NewProc("GetWindowTextLengthW")
)

// conCOM esegue f su un thread con COM pronto (serve alla shell di Windows).
func conCOM(f func()) {
	fatto := make(chan struct{})
	go func() {
		defer close(fatto)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE) == nil {
			defer windows.CoUninitialize()
		}
		f()
	}()
	<-fatto
}

// com chiama il metodo n di un oggetto COM.
//
//go:uintptrescapes
func com(o unsafe.Pointer, n uintptr, a ...uintptr) uintptr {
	vt := *(*unsafe.Pointer)(o)
	fn := *(*uintptr)(unsafe.Add(vt, n*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o)}, a...)...)
	return r
}

// ---- collegamenti .lnk

var (
	bersagli   = map[string]string{}
	bersagliMu sync.Mutex
)

// bersaglio dà l'eseguibile vero di un file (seguendo i collegamenti .lnk).
func bersaglio(p string) string {
	if !strings.EqualFold(filepath.Ext(p), ".lnk") {
		return p
	}
	bersagliMu.Lock()
	defer bersagliMu.Unlock()
	if b, c := bersagli[p]; c {
		return b
	}
	b := leggiLnk(p)
	bersagli[p] = b
	return b
}

func leggiLnk(p string) (dest string) {
	clsid := windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidLink := windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidFile := windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	w, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	conCOM(func() {
		var l, f unsafe.Pointer
		if r, _, _ := pCoCrea.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iidLink)), uintptr(unsafe.Pointer(&l))); r != 0 || l == nil {
			return
		}
		defer com(l, 2)
		if com(l, 0, uintptr(unsafe.Pointer(&iidFile)), uintptr(unsafe.Pointer(&f))) != 0 || f == nil {
			return
		}
		defer com(f, 2)
		if com(f, 5, uintptr(unsafe.Pointer(w)), 0) != 0 { // IPersistFile::Load
			return
		}
		buf := make([]uint16, 1024)
		if com(l, 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0) == 0 { // IShellLink::GetPath
			dest = windows.UTF16ToString(buf)
		}
	})
	return dest
}

// ---- programmi aperti

type processo struct {
	pid      uint32
	percorso string // vuoto se Windows non lo rivela
	nome     string
}
type Processi []processo

func processi() Processi {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	var l Processi
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
		p := processo{pid: e.ProcessID, nome: windows.UTF16ToString(e.ExeFile[:])}
		if q, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID); err == nil {
			buf := make([]uint16, 1024)
			n := uint32(len(buf))
			if windows.QueryFullProcessImageName(q, 0, &buf[0], &n) == nil {
				p.percorso = windows.UTF16ToString(buf[:n])
			}
			windows.CloseHandle(q)
		}
		l = append(l, p)
	}
	return l
}

// di dà i processi nati da quel file.
func (l Processi) di(file string) []uint32 {
	if file == "" {
		return nil
	}
	b := bersaglio(file)
	if !strings.EqualFold(filepath.Ext(b), ".exe") {
		return nil
	}
	if lungo, err := percorsoLungo(b); err == nil {
		b = lungo
	}
	var pid []uint32
	for _, p := range l {
		if strings.EqualFold(p.percorso, b) || (p.percorso == "" && strings.EqualFold(p.nome, filepath.Base(b))) {
			pid = append(pid, p.pid)
		}
	}
	return pid
}

func percorsoLungo(p string) (string, error) {
	w, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 1024)
	n, err := windows.GetLongPathName(w, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return "", errors.New("percorso")
	}
	return windows.UTF16ToString(buf[:n]), nil
}

var (
	finMu    sync.Mutex
	finPid   []uint32
	finTrova windows.HWND
	finCB    = syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(h, &pid)
		for _, p := range finPid {
			if p == pid && windows.IsWindowVisible(h) {
				own, _, _ := pOwner.Call(uintptr(h), 4) // GW_OWNER
				tit, _, _ := pTitolo.Call(uintptr(h))
				if own == 0 && tit > 0 {
					finTrova = h
					return 0
				}
			}
		}
		return 1
	})
)

// portaDavanti mostra la finestra principale di un programma già aperto.
func portaDavanti(pid []uint32) bool {
	if len(pid) == 0 {
		return false
	}
	finMu.Lock()
	defer finMu.Unlock()
	finPid, finTrova = pid, 0
	windows.EnumWindows(finCB, nil)
	if finTrova == 0 {
		return false
	}
	if r, _, _ := pIconic.Call(uintptr(finTrova)); r != 0 {
		pShow.Call(uintptr(finTrova), 9) // SW_RESTORE
	}
	pFront.Call(uintptr(finTrova))
	return true // la finestra c'è: non avviare una seconda copia
}

func lancia(d Destinazione, davanti bool) (err error) {
	cosa, dir := d.Web, ""
	if d.File != "" {
		cosa = d.File
		if !strings.EqualFold(filepath.Ext(cosa), ".lnk") {
			dir = filepath.Dir(cosa) // molti programmi cercano i loro file lì
		}
	}
	mostra := int32(windows.SW_SHOWNORMAL)
	if !davanti {
		mostra = windows.SW_SHOWNOACTIVATE
	}
	conCOM(func() {
		w, e := windows.UTF16PtrFromString(cosa)
		if e != nil {
			err = e
			return
		}
		var wd *uint16
		if dir != "" {
			wd, _ = windows.UTF16PtrFromString(dir)
		}
		err = windows.ShellExecute(0, nil, w, nil, wd, mostra)
	})
	return err
}

// ---- icone

func icona(p string) (b64 string) {
	w, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	iid := windows.GUID{Data1: 0xbcc18b79, Data2: 0xba16, Data3: 0x442f, Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}} // IShellItemImageFactory
	conCOM(func() {
		var o unsafe.Pointer
		if r, _, _ := pCreaVoc.Call(uintptr(unsafe.Pointer(w)), 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&o))); r != 0 || o == nil {
			return
		}
		defer com(o, 2)
		var bmp uintptr
		const lato = 128
		if com(o, 3, uintptr(lato|lato<<32), 4, uintptr(unsafe.Pointer(&bmp))) != 0 || bmp == 0 { // GetImage, solo icona
			return
		}
		defer pDelObj.Call(bmp)
		b64 = bitmapPNG(bmp)
	})
	return b64
}

func bitmapPNG(bmp uintptr) string {
	var info struct {
		Tipo, Larga, Alta, Riga int32
		Piani, Bit              uint16
		Dati                    uintptr
	}
	if r, _, _ := pGetObj.Call(bmp, unsafe.Sizeof(info), uintptr(unsafe.Pointer(&info))); r == 0 || info.Larga <= 0 || info.Alta <= 0 {
		return ""
	}
	testa := struct {
		Dim               uint32
		Larga, Alta       int32
		Piani, Bit        uint16
		Comp, Img         uint32
		PX, PY            int32
		Usati, Importanti uint32
		_                 [4]uint32
	}{Dim: 40, Larga: info.Larga, Alta: -info.Alta, Piani: 1, Bit: 32}
	im := image.NewRGBA(image.Rect(0, 0, int(info.Larga), int(info.Alta)))
	dc, _, _ := pGetDC.Call(0)
	defer pRelDC.Call(0, dc)
	if r, _, _ := pDIBits.Call(dc, bmp, 0, uintptr(info.Alta), uintptr(unsafe.Pointer(&im.Pix[0])), uintptr(unsafe.Pointer(&testa)), 0); r == 0 {
		return ""
	}
	trasparente := true
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+2] = im.Pix[i+2], im.Pix[i]
		trasparente = trasparente && im.Pix[i+3] == 0
	}
	for i := 0; i < len(im.Pix); i += 4 {
		if trasparente { // vecchie icone senza canale alfa
			im.Pix[i+3] = 255
			continue
		}
		for k := range 3 { // il colore premoltiplicato non può superare l'alfa
			im.Pix[i+k] = min(im.Pix[i+k], im.Pix[i+3])
		}
	}
	var b bytes.Buffer
	if png.Encode(&b, im) != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// ---- cercare un programma dal nome

func cartelleMenu() []string {
	scrivania, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0) // anche se spostata su OneDrive
	if err != nil {
		scrivania = filepath.Join(os.Getenv("USERPROFILE"), "Desktop")
	}
	return []string{
		filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`),
		filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs`),
		scrivania,
		filepath.Join(os.Getenv("PUBLIC"), "Desktop"),
	}
}

func cercaProgramma(nome string) string {
	if strings.ContainsAny(nome, `\/:*?"<>|`) {
		return ""
	}
	base := nome
	if strings.EqualFold(filepath.Ext(base), ".exe") {
		base = base[:len(base)-4]
	}
	trovato := ""
	for _, c := range cartelleMenu() {
		filepath.WalkDir(c, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return fs.SkipDir
			}
			e := strings.ToLower(filepath.Ext(p))
			if !d.IsDir() && (e == ".lnk" || e == ".exe") && strings.EqualFold(strings.TrimSuffix(d.Name(), filepath.Ext(p)), base) {
				trovato = p
				return fs.SkipAll
			}
			return nil
		})
		if trovato != "" {
			return trovato
		}
	}
	for _, r := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if k, err := registry.OpenKey(r, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+base+".exe", registry.QUERY_VALUE); err == nil {
			v, _, err := k.GetStringValue("")
			k.Close()
			if v = strings.Trim(v, `"`); err == nil && esiste(v) {
				return v
			}
		}
	}
	if p, err := exec.LookPath(base + ".exe"); err == nil && filepath.IsAbs(p) {
		return p
	}
	return ""
}

func cartellaProgrammi() string {
	if p := os.Getenv("ProgramFiles"); esiste(p) {
		return p
	}
	return ""
}

func linguaSistema() string {
	if l, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME); err == nil && len(l) > 0 && len(l[0]) >= 2 {
		if c := strings.ToLower(l[0][:2]); linguaNota(c) {
			return c
		}
	}
	return "en"
}

// ---- avvio automatico con Windows (solo per l'utente attuale)

const (
	chiaveAvvio = `Software\Microsoft\Windows\CurrentVersion\Run`
	// qui Gestione attività segna le app di avvio disattivate dall'utente
	chiaveApprova = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	voceAvvio     = "Avvio Stazione IU6CWS"
)

func autoAttivo() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, chiaveAvvio, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if _, _, err = k.GetStringValue(voceAvvio); err != nil {
		return false
	}
	if a, err := registry.OpenKey(registry.CURRENT_USER, chiaveApprova, registry.QUERY_VALUE); err == nil {
		defer a.Close()
		if b, _, err := a.GetBinaryValue(voceAvvio); err == nil && len(b) > 0 && b[0]&1 == 1 {
			return false // disattivata da Gestione attività
		}
	}
	return true
}

func impostaAuto(acceso bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, chiaveAvvio, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !acceso {
		if err = k.DeleteValue(voceAvvio); errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if a, err := registry.OpenKey(registry.CURRENT_USER, chiaveApprova, registry.SET_VALUE); err == nil {
		a.DeleteValue(voceAvvio)
		a.Close()
	}
	return k.SetStringValue(voceAvvio, `"`+exe+`"`)
}
