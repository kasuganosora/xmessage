//go:build darwin

package panel

// AppKit file drops, wired without CGO. The ui library's platform layer pumps
// Cocoa events but does not expose NSDraggingDestination, so the host app
// installs a small Objective-C subclass on the key window's content view:
//
//   - registerForDraggedTypes: registers NSFilenamesPboardType / public.file-url
//   - draggingEntered: / draggingUpdated: return NSDragOperationCopy
//   - performDragOperation: reads the pasteboard and hands paths to Go
//
// All callbacks run on the Cocoa main thread; HandleDroppedFiles only does
// path normalization before hopping back onto the UI task queue.

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	nsFilenamesPboardType   = "NSFilenamesPboardType"
	nsPasteboardTypeFileURL = "public.file-url"
	nsDragOperationCopy     = uintptr(1)
	maxPasteboardItems      = 64
)

type objcBridge struct {
	msgSend           uintptr
	getClass          uintptr
	selRegister       uintptr
	objectGetClass    uintptr
	objectSetClass    uintptr
	allocateClassPair uintptr
	registerClassPair uintptr
	classAddMethod    uintptr
	filenamesType     uintptr // retained NSString, safe to use from callbacks
	fileURLType       uintptr
}

// selectors and class names must stay alive for the lifetime of the process:
// sel_registerName and objc_allocateClassPair keep the pointers we pass in.
var (
	dropCStrings     []*byte
	dropSelMu        sync.Mutex
	dropSel          = map[string]uintptr{}
	dropHandlerMu    sync.RWMutex
	dropHandler      func([]string)
	dropCallbackOnce sync.Once
	dropCallbackErr  error
	dropIMPs         []uintptr
)

func cstring(s string) *byte {
	b := []byte(s + "\x00")
	p := &b[0]
	dropCStrings = append(dropCStrings, p)
	return p
}

func (o *objcBridge) sel(name string) uintptr {
	dropSelMu.Lock()
	defer dropSelMu.Unlock()
	if s, ok := dropSel[name]; ok {
		return s
	}
	r, _, _ := purego.SyscallN(o.selRegister, uintptr(unsafe.Pointer(cstring(name))))
	dropSel[name] = r
	return r
}

func (o *objcBridge) send(obj uintptr, sel uintptr, args ...uintptr) uintptr {
	if obj == 0 || sel == 0 {
		return 0
	}
	call := make([]uintptr, 0, 2+len(args))
	call = append(call, o.msgSend, obj, sel)
	call = append(call, args...)
	r, _, _ := purego.SyscallN(call[0], call[1:]...)
	return r
}

func (o *objcBridge) class(name string) uintptr {
	r, _, _ := purego.SyscallN(o.getClass, uintptr(unsafe.Pointer(cstring(name))))
	return r
}

// nsString makes an autoreleased NSString from a Go string.
func (o *objcBridge) nsString(s string) uintptr {
	return o.send(o.class("NSString"), o.sel("stringWithUTF8String:"),
		uintptr(unsafe.Pointer(cstring(s))))
}

// goString copies a NUL-terminated UTF8String into Go memory.
func goString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	p := (*byte)(unsafe.Pointer(ptr))
	var b []byte
	for i := 0; i < 4096 && *p != 0; i++ {
		b = append(b, *p)
		p = (*byte)(unsafe.Add(unsafe.Pointer(p), 1))
	}
	return string(b)
}

func loadObjcBridge() (*objcBridge, error) {
	objc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY)
	if err != nil {
		return nil, err
	}
	// AppKit/Foundation are already loaded by the ui platform; dlopen again is
	// cheap and makes this bridge independent of the library's init order.
	_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	_, _ = purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	o := &objcBridge{}
	for _, f := range []struct {
		name string
		dst  *uintptr
	}{
		{"objc_msgSend", &o.msgSend},
		{"objc_getClass", &o.getClass},
		{"sel_registerName", &o.selRegister},
		{"object_getClass", &o.objectGetClass},
		{"object_setClass", &o.objectSetClass},
		{"objc_allocateClassPair", &o.allocateClassPair},
		{"objc_registerClassPair", &o.registerClassPair},
		{"class_addMethod", &o.classAddMethod},
	} {
		sym, err := purego.Dlsym(objc, f.name)
		if err != nil || sym == 0 {
			return nil, fmt.Errorf("缺少 Objective-C 运行时符号 %s: %v", f.name, err)
		}
		*f.dst = sym
	}
	return o, nil
}

// pasteboardPaths reads the filenames from an NSDraggingInfo sender. Modern
// Finder drags expose file URLs; older ones expose a property list of paths.
func (o *objcBridge) pasteboardPaths(sender uintptr) []string {
	pb := o.send(sender, o.sel("draggingPasteboard"))
	if pb == 0 {
		return nil
	}
	out := make([]string, 0, 4)
	list := o.send(pb, o.sel("propertyListForType:"), o.filenamesType)
	count := o.send(list, o.sel("count"))
	if count > maxPasteboardItems {
		count = maxPasteboardItems
	}
	for i := uintptr(0); i < count; i++ {
		item := o.send(list, o.sel("objectAtIndex:"), i)
		if item == 0 {
			continue
		}
		s := goString(o.send(item, o.sel("UTF8String")))
		if s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		// A single public.file-url string covers the modern pasteboard shape.
		url := goString(o.send(o.send(pb, o.sel("stringForType:"), o.fileURLType), o.sel("UTF8String")))
		if strings.HasPrefix(url, "file://") {
			out = append(out, url)
		}
	}
	return out
}

func currentDropHandler() func([]string) {
	dropHandlerMu.RLock()
	defer dropHandlerMu.RUnlock()
	return dropHandler
}

func (o *objcBridge) draggingEntered(_, _, sender uintptr) uintptr {
	if len(o.pasteboardPaths(sender)) == 0 {
		return 0
	}
	return nsDragOperationCopy
}

func (o *objcBridge) performDragOperation(_, _, sender uintptr) uintptr {
	paths := o.pasteboardPaths(sender)
	if len(paths) == 0 {
		return 0
	}
	if h := currentDropHandler(); h != nil {
		h(paths)
	}
	return 1
}

func boolTypeEncoding() string {
	// Objective-C BOOL is C99 _Bool on arm64 and signed char on amd64.
	if runtime.GOARCH == "arm64" {
		return "B@:@"
	}
	return "c@:@"
}

func installWindowDropTarget(handler func([]string)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	o, err := loadObjcBridge()
	if err != nil {
		return err
	}
	app := o.send(o.class("NSApplication"), o.sel("sharedApplication"))
	win := o.send(app, o.sel("keyWindow"))
	if win == 0 {
		win = o.send(app, o.sel("mainWindow"))
	}
	if win == 0 {
		// Before NSApp is activated neither keyWindow nor mainWindow is set,
		// but the created window is already in the app's window list.
		win = o.send(o.send(app, o.sel("windows")), o.sel("firstObject"))
	}
	if win == 0 {
		return fmt.Errorf("AppKit 主窗口尚未创建")
	}
	view := o.send(win, o.sel("contentView"))
	if view == 0 {
		return fmt.Errorf("AppKit 主窗口没有 contentView")
	}
	dropHandlerMu.Lock()
	dropHandler = handler
	dropHandlerMu.Unlock()

	// Retain the two type constants: callbacks run inside Cocoa autorelease
	// pools and must not allocate Go C-strings or NSStrings on the event thread.
	o.filenamesType = o.send(o.nsString(nsFilenamesPboardType), o.sel("retain"))
	o.fileURLType = o.send(o.nsString(nsPasteboardTypeFileURL), o.sel("retain"))
	if o.filenamesType == 0 {
		return fmt.Errorf("构造拖放类型常量失败")
	}

	// A fresh subclass per process avoids clashing with a previously
	// registered class name (e.g. after an in-process restart).
	super, _, _ := purego.SyscallN(o.objectGetClass, view)
	name := fmt.Sprintf("MatrixClientDropView_%d", os.Getpid())
	cls, _, _ := purego.SyscallN(o.allocateClassPair, super,
		uintptr(unsafe.Pointer(cstring(name))), 0)
	if cls == 0 {
		return fmt.Errorf("创建 NSView 子类失败")
	}
	dropCallbackOnce.Do(func() {
		enter := purego.NewCallback(o.draggingEntered)
		perform := purego.NewCallback(o.performDragOperation)
		dropIMPs = []uintptr{enter, perform}
	})
	if dropCallbackErr != nil {
		return dropCallbackErr
	}
	if len(dropIMPs) != 2 {
		return fmt.Errorf("拖放回调未注册")
	}
	for _, m := range []struct {
		name  string
		imp   uintptr
		types string
	}{
		{"draggingEntered:", dropIMPs[0], "Q@:@"},
		{"draggingUpdated:", dropIMPs[0], "Q@:@"},
		{"draggingExited:", dropIMPs[0], "v@:@"},
		{"performDragOperation:", dropIMPs[1], boolTypeEncoding()},
	} {
		ok, _, _ := purego.SyscallN(o.classAddMethod, cls, o.sel(m.name), m.imp,
			uintptr(unsafe.Pointer(cstring(m.types))))
		if ok == 0 {
			return fmt.Errorf("注册 %s 失败", m.name)
		}
	}
	purego.SyscallN(o.registerClassPair, cls)
	// Subclass adds no ivars, so isa-swizzling the instance is layout-safe.
	purego.SyscallN(o.objectSetClass, view, cls)

	// arrayWithObjects: is variadic; a C-variadic trampoline cannot reliably
	// pass the nil sentinel on every ABI, so build the array with fixed-arity
	// constructors instead.
	array := o.send(o.class("NSArray"), o.sel("arrayWithObject:"), o.filenamesType)
	array = o.send(array, o.sel("arrayByAddingObject:"), o.fileURLType)
	if array == 0 {
		return fmt.Errorf("构造拖放类型列表失败")
	}
	o.send(view, o.sel("registerForDraggedTypes:"), array)
	return nil
}
