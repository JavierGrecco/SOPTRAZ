//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
)

const (
	darwinStorageRTLDLazy  = 1
	darwinIOServicePlane   = "IOService"
	maxDarwinRegistryEdges = 1024
)

type darwinRegistryMountInspector interface {
	SourceMounted(context.Context, string, []string) (bool, bool, error)
}

type darwinNativeRegistryInspector struct{}

type darwinStorageAPI struct {
	handles                []uintptr
	sessionCreate          func(uintptr) uintptr
	diskCreateFromBSDName  func(uintptr, uintptr, *byte) uintptr
	diskCopyIOMedia        func(uintptr) uint32
	cfRelease              func(uintptr)
	objectRelease          func(uint32) int32
	registryEntryID        func(uint32, *uint64) int32
	parentIterator         func(uint32, *byte, *uint32) int32
	iteratorNext           func(uint32) uint32
	objectConformsTo       func(uint32, *byte) uint32
	objectGetClass         func(uint32, *byte) int32
	registryCreateCFProp   func(uint32, uintptr, uintptr, uint32) uintptr
	registrySearchCFProp   func(uint32, *byte, uintptr, uintptr, uint32) uintptr
	cfStringCreate         func(uintptr, *byte, uint32) uintptr
	cfStringGetCString     func(uintptr, *byte, int64, uint32) uint8
	cfGetTypeID            func(uintptr) uintptr
	cfStringGetTypeID      func() uintptr
	cfDictionaryGetTypeID  func() uintptr
	cfDictionaryGetValue   func(uintptr, uintptr) uintptr
	cfArrayGetTypeID       func() uintptr
	cfArrayGetCount        func(uintptr) int64
	cfArrayGetValueAtIndex func(uintptr, int64) uintptr
	cfNumberGetTypeID      func() uintptr
	cfNumberGetValue       func(uintptr, int64, *int64) uint8
	cfBooleanGetTypeID     func() uintptr
	cfBooleanGetValue      func(uintptr) uint8
}

var (
	darwinStorageAPIOnce    sync.Once
	darwinStorageAPIValue   *darwinStorageAPI
	darwinStorageAPILoadErr error
)

func loadDarwinStorageAPI() (*darwinStorageAPI, error) {
	darwinStorageAPIOnce.Do(func() {
		diskHandle, err := purego.Dlopen(
			"/System/Library/Frameworks/DiskArbitration.framework/DiskArbitration",
			darwinStorageRTLDLazy,
		)
		if err != nil {
			darwinStorageAPILoadErr = errors.New("no se pudo cargar Disk Arbitration")
			return
		}
		ioKitHandle, err := purego.Dlopen(
			"/System/Library/Frameworks/IOKit.framework/IOKit",
			darwinStorageRTLDLazy,
		)
		if err != nil {
			darwinStorageAPILoadErr = errors.New("no se pudo cargar IOKit")
			return
		}
		coreFoundationHandle, err := purego.Dlopen(
			"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation",
			darwinStorageRTLDLazy,
		)
		if err != nil {
			darwinStorageAPILoadErr = errors.New("no se pudo cargar Core Foundation")
			return
		}

		resolve := func(handle uintptr, name string) (uintptr, error) {
			symbol, symbolErr := purego.Dlsym(handle, name)
			if symbolErr != nil {
				return 0, fmt.Errorf("símbolo nativo no disponible: %s", name)
			}
			return symbol, nil
		}
		symbols := make(map[string]uintptr, 25)
		for _, item := range []struct {
			handle uintptr
			name   string
		}{
			{diskHandle, "DASessionCreate"},
			{diskHandle, "DADiskCreateFromBSDName"},
			{diskHandle, "DADiskCopyIOMedia"},
			{coreFoundationHandle, "CFRelease"},
			{ioKitHandle, "IOObjectRelease"},
			{ioKitHandle, "IORegistryEntryGetRegistryEntryID"},
			{ioKitHandle, "IORegistryEntryGetParentIterator"},
			{ioKitHandle, "IOIteratorNext"},
			{ioKitHandle, "IOObjectConformsTo"},
			{ioKitHandle, "IOObjectGetClass"},
			{ioKitHandle, "IORegistryEntryCreateCFProperty"},
			{ioKitHandle, "IORegistryEntrySearchCFProperty"},
			{coreFoundationHandle, "CFStringCreateWithCString"},
			{coreFoundationHandle, "CFStringGetCString"},
			{coreFoundationHandle, "CFGetTypeID"},
			{coreFoundationHandle, "CFStringGetTypeID"},
			{coreFoundationHandle, "CFDictionaryGetTypeID"},
			{coreFoundationHandle, "CFDictionaryGetValue"},
			{coreFoundationHandle, "CFArrayGetTypeID"},
			{coreFoundationHandle, "CFArrayGetCount"},
			{coreFoundationHandle, "CFArrayGetValueAtIndex"},
			{coreFoundationHandle, "CFNumberGetTypeID"},
			{coreFoundationHandle, "CFNumberGetValue"},
			{coreFoundationHandle, "CFBooleanGetTypeID"},
			{coreFoundationHandle, "CFBooleanGetValue"},
		} {
			symbol, symbolErr := resolve(item.handle, item.name)
			if symbolErr != nil {
				darwinStorageAPILoadErr = symbolErr
				return
			}
			symbols[item.name] = symbol
		}

		api := &darwinStorageAPI{handles: []uintptr{diskHandle, ioKitHandle, coreFoundationHandle}}
		purego.RegisterFunc(&api.sessionCreate, symbols["DASessionCreate"])
		purego.RegisterFunc(&api.diskCreateFromBSDName, symbols["DADiskCreateFromBSDName"])
		purego.RegisterFunc(&api.diskCopyIOMedia, symbols["DADiskCopyIOMedia"])
		purego.RegisterFunc(&api.cfRelease, symbols["CFRelease"])
		purego.RegisterFunc(&api.objectRelease, symbols["IOObjectRelease"])
		purego.RegisterFunc(&api.registryEntryID, symbols["IORegistryEntryGetRegistryEntryID"])
		purego.RegisterFunc(&api.parentIterator, symbols["IORegistryEntryGetParentIterator"])
		purego.RegisterFunc(&api.iteratorNext, symbols["IOIteratorNext"])
		purego.RegisterFunc(&api.objectConformsTo, symbols["IOObjectConformsTo"])
		purego.RegisterFunc(&api.objectGetClass, symbols["IOObjectGetClass"])
		purego.RegisterFunc(&api.registryCreateCFProp, symbols["IORegistryEntryCreateCFProperty"])
		purego.RegisterFunc(&api.registrySearchCFProp, symbols["IORegistryEntrySearchCFProperty"])
		purego.RegisterFunc(&api.cfStringCreate, symbols["CFStringCreateWithCString"])
		purego.RegisterFunc(&api.cfStringGetCString, symbols["CFStringGetCString"])
		purego.RegisterFunc(&api.cfGetTypeID, symbols["CFGetTypeID"])
		purego.RegisterFunc(&api.cfStringGetTypeID, symbols["CFStringGetTypeID"])
		purego.RegisterFunc(&api.cfDictionaryGetTypeID, symbols["CFDictionaryGetTypeID"])
		purego.RegisterFunc(&api.cfDictionaryGetValue, symbols["CFDictionaryGetValue"])
		purego.RegisterFunc(&api.cfArrayGetTypeID, symbols["CFArrayGetTypeID"])
		purego.RegisterFunc(&api.cfArrayGetCount, symbols["CFArrayGetCount"])
		purego.RegisterFunc(&api.cfArrayGetValueAtIndex, symbols["CFArrayGetValueAtIndex"])
		purego.RegisterFunc(&api.cfNumberGetTypeID, symbols["CFNumberGetTypeID"])
		purego.RegisterFunc(&api.cfNumberGetValue, symbols["CFNumberGetValue"])
		purego.RegisterFunc(&api.cfBooleanGetTypeID, symbols["CFBooleanGetTypeID"])
		purego.RegisterFunc(&api.cfBooleanGetValue, symbols["CFBooleanGetValue"])
		darwinStorageAPIValue = api
	})
	if darwinStorageAPILoadErr != nil {
		return nil, darwinStorageAPILoadErr
	}
	if darwinStorageAPIValue == nil {
		return nil, errors.New("las API nativas de almacenamiento macOS no están disponibles")
	}
	return darwinStorageAPIValue, nil
}

func (darwinNativeRegistryInspector) SourceMounted(
	ctx context.Context,
	sourceBSDName string,
	mountedBSDNames []string,
) (bool, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	if !validDarwinBSDName(sourceBSDName) || len(mountedBSDNames) == 0 ||
		len(mountedBSDNames) > maxDarwinMountEntries {
		return false, false, nil
	}

	api, err := loadDarwinStorageAPI()
	if err != nil {
		return false, false, err
	}
	session := api.sessionCreate(0)
	if session == 0 {
		return false, false, errors.New("Disk Arbitration no pudo crear una sesión de inspección")
	}
	defer api.cfRelease(session)

	sourceMedia, err := api.mediaForBSDName(session, sourceBSDName)
	if err != nil {
		return false, false, err
	}
	sourceID, idErr := api.registryID(sourceMedia)
	releaseErr := api.releaseObject(sourceMedia)
	if idErr != nil {
		return false, false, idErr
	}
	if releaseErr != nil {
		return false, false, releaseErr
	}

	complete := true
	seen := make(map[string]struct{}, len(mountedBSDNames))
	for _, mountedName := range mountedBSDNames {
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
		if !validDarwinBSDName(mountedName) {
			complete = false
			continue
		}
		if _, exists := seen[mountedName]; exists {
			continue
		}
		seen[mountedName] = struct{}{}
		if mountedName == sourceBSDName {
			return true, true, nil
		}

		mountedMedia, mediaErr := api.mediaForBSDName(session, mountedName)
		if mediaErr != nil {
			complete = false
			continue
		}
		matched, ancestryComplete, ancestryErr := api.mediaHasAncestor(ctx, mountedMedia, sourceID)
		mountedReleaseErr := api.releaseObject(mountedMedia)
		if ancestryErr != nil {
			return false, false, ancestryErr
		}
		if mountedReleaseErr != nil {
			complete = false
		}
		if matched {
			// A positive parent-chain match is sufficient to block the source,
			// even if another branch of the same registry graph was unavailable.
			return true, true, nil
		}
		if !ancestryComplete {
			complete = false
		}
	}
	return false, complete, nil
}

func (api *darwinStorageAPI) mediaForBSDName(session uintptr, name string) (uint32, error) {
	if !validDarwinBSDName(name) {
		return 0, errors.New("nombre BSD de almacenamiento macOS inválido")
	}
	cName := make([]byte, len(name)+1)
	copy(cName, name)
	disk := api.diskCreateFromBSDName(0, session, &cName[0])
	runtime.KeepAlive(cName)
	if disk == 0 {
		return 0, errors.New("Disk Arbitration no pudo resolver el medio solicitado")
	}
	defer api.cfRelease(disk)

	media := api.diskCopyIOMedia(disk)
	if media == 0 {
		return 0, errors.New("Disk Arbitration no devolvió el objeto IOMedia")
	}
	return media, nil
}

const darwinIOKitClassNameBytes = 128

// ClassName returns the exact runtime class reported by the public IOKit API.
// It is descriptive evidence only; no class name alone establishes hardware.
func (api *darwinStorageAPI) ClassName(entry uint32) (string, error) {
	if entry == 0 || api.objectGetClass == nil {
		return "", errors.New("IOKit no puede consultar la clase del objeto")
	}
	buffer := make([]byte, darwinIOKitClassNameBytes)
	if result := api.objectGetClass(entry, &buffer[0]); result != 0 {
		return "", fmt.Errorf("IOKit no pudo consultar la clase del objeto: código %d", result)
	}
	terminator := strings.IndexByte(string(buffer), 0)
	if terminator <= 0 {
		return "", errors.New("IOKit devolvió un nombre de clase vacío o sin terminador")
	}
	className := string(buffer[:terminator])
	for _, character := range className {
		if character < 0x21 || character > 0x7e {
			return "", errors.New("IOKit devolvió un nombre de clase no imprimible")
		}
	}
	return className, nil
}

func (api *darwinStorageAPI) registryID(entry uint32) (uint64, error) {
	var id uint64
	if entry == 0 || api.registryEntryID(entry, &id) != 0 || id == 0 {
		return 0, errors.New("IOKit no devolvió una identidad de instancia para el medio")
	}
	return id, nil
}

func (api *darwinStorageAPI) releaseObject(object uint32) error {
	if object == 0 || api.objectRelease(object) != 0 {
		return errors.New("IOKit no pudo liberar una referencia de objeto")
	}
	return nil
}

func (api *darwinStorageAPI) mediaHasAncestor(
	ctx context.Context,
	media uint32,
	ancestorID uint64,
) (matched bool, complete bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	rootID, err := api.registryID(media)
	if err != nil {
		return false, false, err
	}
	if rootID == ancestorID {
		return true, true, nil
	}

	type queuedEntry struct {
		handle uint32
		id     uint64
		depth  int
	}
	queue := []queuedEntry{{handle: media, id: rootID}}
	visited := map[uint64]struct{}{rootID: {}}
	defer func() {
		// The root is owned by the caller. Every iterator-returned parent is
		// owned here, including handles left in the queue after an early exit.
		for index := 1; index < len(queue); index++ {
			if api.objectRelease(queue[index].handle) != 0 {
				complete = false
			}
		}
	}()

	plane := append([]byte(darwinIOServicePlane), 0)
	complete = true
	edgesSeen := 0
	for index := 0; index < len(queue); index++ {
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
		current := queue[index]
		if current.id == ancestorID {
			return true, true, nil
		}
		if current.depth >= maxDarwinRegistryDepth {
			complete = false
			continue
		}
		var iterator uint32
		iteratorResult := api.parentIterator(current.handle, &plane[0], &iterator)
		if iteratorResult != 0 || iterator == 0 {
			if iterator != 0 && api.objectRelease(iterator) != 0 {
				complete = false
			}
			complete = false
			continue
		}
		for {
			if err := ctx.Err(); err != nil {
				if api.objectRelease(iterator) != 0 {
					complete = false
				}
				return false, false, err
			}
			parent := api.iteratorNext(iterator)
			if parent == 0 {
				break
			}
			edgesSeen++
			if edgesSeen > maxDarwinRegistryEdges {
				if api.objectRelease(parent) != 0 {
					complete = false
				}
				complete = false
				break
			}
			parentID, idErr := api.registryID(parent)
			if idErr != nil {
				if api.objectRelease(parent) != 0 {
					complete = false
				}
				complete = false
				continue
			}
			if _, exists := visited[parentID]; exists {
				if api.objectRelease(parent) != 0 {
					complete = false
				}
				continue
			}
			if len(visited) >= maxDarwinRegistryNodes || len(queue) >= maxDarwinRegistryNodes {
				if api.objectRelease(parent) != 0 {
					complete = false
				}
				complete = false
				continue
			}
			visited[parentID] = struct{}{}
			queue = append(queue, queuedEntry{
				handle: parent,
				id:     parentID,
				depth:  current.depth + 1,
			})
		}
		if api.objectRelease(iterator) != 0 {
			complete = false
		}
	}
	return false, complete, nil
}

func validDarwinBSDName(name string) bool {
	if !strings.HasPrefix(name, "disk") {
		return false
	}
	index := 4
	readDigits := func() bool {
		start := index
		for index < len(name) && name[index] >= '0' && name[index] <= '9' {
			index++
		}
		return index > start
	}
	if !readDigits() {
		return false
	}
	for index < len(name) {
		if name[index] != 's' {
			return false
		}
		index++
		if !readDigits() {
			return false
		}
	}
	return true
}
