//go:build darwin

package macos

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"macos-diskclean/internal/core"
)

const nsUTF8StringEncoding = 4

var (
	objcInitOnce sync.Once
	objcInitErr  error

	libObjC       uintptr
	libFoundation uintptr

	msgSendAddr uintptr
	poolPushFn  uintptr
	poolPopFn   uintptr

	selAlloc              objc.SEL
	selInitWithBytesLen   objc.SEL
	selAutorelease        objc.SEL
	selUTF8String         objc.SEL
	selLengthOfBytesUTF8  objc.SEL
	selFileURLWithPath    objc.SEL
	selDefaultManager     objc.SEL
	selTrashItemAtURL     objc.SEL
	selPath               objc.SEL
	selLocalizedDesc      objc.SEL
	selGetResourceValue   objc.SEL
	selUnsignedLongLong   objc.SEL
	selSharedWorkspace    objc.SEL
	selRunningApps        objc.SEL
	selCount              objc.SEL
	selObjectAtIndex      objc.SEL
	selBundleIdentifier   objc.SEL
	selLocalizedName      objc.SEL

	clsNSString      objc.ID
	clsNSURL         objc.ID
	clsNSFileManager objc.ID

	appKitMu       sync.Mutex
	appKitLoaded   bool
	clsNSWorkspace objc.ID

	workspaceMu sync.Mutex
)

func initFoundation() error {
	objcInitOnce.Do(func() {
		var err error
		libObjC, err = purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			objcInitErr = err
			return
		}
		libFoundation, err = purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			objcInitErr = err
			return
		}

		msgSendAddr, err = purego.Dlsym(libObjC, "objc_msgSend")
		if err != nil {
			objcInitErr = err
			return
		}
		poolPushFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPush")
		if err != nil {
			objcInitErr = err
			return
		}
		poolPopFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPop")
		if err != nil {
			objcInitErr = err
			return
		}

		clsNSString = objc.ID(objc.GetClass("NSString"))
		clsNSURL = objc.ID(objc.GetClass("NSURL"))
		clsNSFileManager = objc.ID(objc.GetClass("NSFileManager"))

		selAlloc = objc.RegisterName("alloc")
		selInitWithBytesLen = objc.RegisterName("initWithBytes:length:encoding:")
		selAutorelease = objc.RegisterName("autorelease")
		selUTF8String = objc.RegisterName("UTF8String")
		selLengthOfBytesUTF8 = objc.RegisterName("lengthOfBytesUsingEncoding:")
		selFileURLWithPath = objc.RegisterName("fileURLWithPath:")
		selDefaultManager = objc.RegisterName("defaultManager")
		selTrashItemAtURL = objc.RegisterName("trashItemAtURL:resultingItemURL:error:")
		selPath = objc.RegisterName("path")
		selLocalizedDesc = objc.RegisterName("localizedDescription")
		selGetResourceValue = objc.RegisterName("getResourceValue:forKey:error:")
		selUnsignedLongLong = objc.RegisterName("unsignedLongLongValue")
		selSharedWorkspace = objc.RegisterName("sharedWorkspace")
		selRunningApps = objc.RegisterName("runningApplications")
		selCount = objc.RegisterName("count")
		selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		selBundleIdentifier = objc.RegisterName("bundleIdentifier")
		selLocalizedName = objc.RegisterName("localizedName")
	})
	return objcInitErr
}

func ensureAppKit() objc.ID {
	appKitMu.Lock()
	defer appKitMu.Unlock()
	if !appKitLoaded {
		_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		clsNSWorkspace = objc.ID(objc.GetClass("NSWorkspace"))
		appKitLoaded = true
	}
	return clsNSWorkspace
}

// withAutoreleasePool locks the goroutine to its OS thread for the entire lifetime of the
// Objective-C autorelease pool. Popping a pool on a different OS thread after Go scheduler
// migration crashes libobjc (SIGSEGV in AutoreleasePoolPage::pop).
func withAutoreleasePool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool, _, _ := purego.SyscallN(poolPushFn)
	defer purego.SyscallN(poolPopFn, pool)
	fn()
}

//go:uintptrescapes
func msgSend(obj objc.ID, sel objc.SEL, args ...uintptr) objc.ID {
	var a [10]uintptr
	a[0] = uintptr(obj)
	a[1] = uintptr(sel)
	n := copy(a[2:], args)
	r, _, _ := purego.SyscallN(msgSendAddr, a[:n+2]...)
	return objc.ID(r)
}

func nsString(s string) objc.ID {
	b := unsafe.StringData(s)
	raw := msgSend(msgSend(clsNSString, selAlloc), selInitWithBytesLen,
		uintptr(unsafe.Pointer(b)), uintptr(len(s)), nsUTF8StringEncoding)
	runtime.KeepAlive(s)
	if raw == 0 {
		return 0
	}
	return msgSend(raw, selAutorelease)
}

func foundationStringConst(name string) objc.ID {
	p, err := purego.Dlsym(libFoundation, name)
	if err != nil || p == 0 {
		return nsString(name)
	}
	return **(**objc.ID)(unsafe.Pointer(&p))
}

func goString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := msgSend(id, selUTF8String)
	if p == 0 {
		return ""
	}
	n := int(msgSend(id, selLengthOfBytesUTF8, nsUTF8StringEncoding))
	if n <= 0 {
		return ""
	}
	return string(unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), n))
}

// MoveToTrash moves a user-owned file or folder to the macOS Trash using NSFileManager.
// It preserves Finder "Put Back" metadata, avoids Finder Automation permission prompts,
// and handles name collisions automatically.
func MoveToTrash(absPath string) (string, error) {
	if err := initFoundation(); err != nil {
		return "", err
	}
	clean := filepath.Clean(absPath)
	if _, err := os.Lstat(clean); err != nil {
		return "", err
	}

	var trashPath string
	var retErr error
	withAutoreleasePool(func() {
		url := msgSend(clsNSURL, selFileURLWithPath, uintptr(nsString(clean)))
		if url == 0 {
			retErr = fmt.Errorf("failed to construct NSURL for %s", clean)
			return
		}
		fm := msgSend(clsNSFileManager, selDefaultManager)
		var resultingURL objc.ID
		var nsErr objc.ID
		var pin runtime.Pinner
		pin.Pin(&resultingURL)
		pin.Pin(&nsErr)
		defer pin.Unpin()

		ok := byte(msgSend(fm, selTrashItemAtURL,
			uintptr(url),
			uintptr(unsafe.Pointer(&resultingURL)),
			uintptr(unsafe.Pointer(&nsErr)))) != 0
		if !ok {
			if nsErr != 0 {
				desc := msgSend(nsErr, selLocalizedDesc)
				retErr = errors.New(goString(desc))
			} else {
				retErr = fmt.Errorf("NSFileManager failed to move %s to Trash", clean)
			}
			return
		}
		if resultingURL != 0 {
			p := msgSend(resultingURL, selPath)
			trashPath = goString(p)
		}
	})
	return trashPath, retErr
}

// QueryDiskUsage queries macOS volume capacity using NSURLVolumeAvailableCapacityForImportantUsageKey,
// matching macOS System Settings › Storage.
func QueryDiskUsage(mountPath string) (core.DiskUsage, error) {
	if mountPath == "" {
		mountPath = "/"
	}
	if err := initFoundation(); err != nil {
		return core.DiskUsage{}, err
	}
	usage := core.DiskUsage{
		VolumeName: "Macintosh HD",
		MountPath:  mountPath,
	}
	var retErr error
	withAutoreleasePool(func() {
		url := msgSend(clsNSURL, selFileURLWithPath, uintptr(nsString(mountPath)))
		if url == 0 {
			retErr = fmt.Errorf("invalid mount path: %s", mountPath)
			return
		}

		getResource := func(keyName string) (objc.ID, bool) {
			var val objc.ID
			var nsErr objc.ID
			var pin runtime.Pinner
			pin.Pin(&val)
			pin.Pin(&nsErr)
			defer pin.Unpin()
			key := foundationStringConst(keyName)
			ok := byte(msgSend(url, selGetResourceValue,
				uintptr(unsafe.Pointer(&val)),
				uintptr(key),
				uintptr(unsafe.Pointer(&nsErr)))) != 0
			if !ok || val == 0 {
				return 0, false
			}
			return val, true
		}

		if val, ok := getResource("NSURLVolumeNameKey"); ok {
			if name := goString(val); name != "" {
				usage.VolumeName = name
			}
		}

		totalVal, okT := getResource("NSURLVolumeTotalCapacityKey")
		if !okT {
			retErr = errors.New("unable to query volume total capacity")
			return
		}
		usage.TotalBytes = uint64(msgSend(totalVal, selUnsignedLongLong))

		var availImportant, availRaw uint64
		var okI, okR bool
		if val, ok := getResource("NSURLVolumeAvailableCapacityForImportantUsageKey"); ok {
			availImportant = uint64(msgSend(val, selUnsignedLongLong))
			okI = true
		}
		if val, ok := getResource("NSURLVolumeAvailableCapacityKey"); ok {
			availRaw = uint64(msgSend(val, selUnsignedLongLong))
			okR = true
		}
		if okI {
			usage.AvailableBytes = availImportant
		} else if okR {
			usage.AvailableBytes = availRaw
		}
		if usage.TotalBytes >= usage.AvailableBytes {
			usage.UsedBytes = usage.TotalBytes - usage.AvailableBytes
		}
		if okI && okR && availImportant > availRaw {
			usage.PurgeableBytes = availImportant - availRaw
		}
	})
	return usage, retErr
}

// RunningWorkspaceApps returns lowercased app names and bundle IDs from NSWorkspace.runningApplications.
// Serialized and OS-thread-locked to keep AppKit + autorelease pool safe under high goroutine concurrency.
func RunningWorkspaceApps() (names map[string]bool, bundleIDs map[string]bool) {
	names = make(map[string]bool)
	bundleIDs = make(map[string]bool)
	if err := initFoundation(); err != nil {
		return names, bundleIDs
	}
	clsWS := ensureAppKit()
	if clsWS == 0 {
		return names, bundleIDs
	}

	workspaceMu.Lock()
	defer workspaceMu.Unlock()

	withAutoreleasePool(func() {
		ws := msgSend(clsWS, selSharedWorkspace)
		if ws == 0 {
			return
		}
		apps := msgSend(ws, selRunningApps)
		if apps == 0 {
			return
		}
		n := uintptr(msgSend(apps, selCount))
		for i := uintptr(0); i < n; i++ {
			app := msgSend(apps, selObjectAtIndex, i)
			if app == 0 {
				continue
			}
			if bid := goString(msgSend(app, selBundleIdentifier)); bid != "" {
				bundleIDs[toLowerASCII(bid)] = true
			}
			if nm := goString(msgSend(app, selLocalizedName)); nm != "" {
				names[toLowerASCII(nm)] = true
			}
		}
	})
	return names, bundleIDs
}

func toLowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
