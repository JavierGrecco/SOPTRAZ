//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
)

const (
	darwinCFStringEncodingUTF8 = 0x08000100
	maxDarwinAPFSRegistryDepth = 32
	maxDarwinAPFSParents       = maxDarwinPhysicalMedia

	darwinAPFSVolumeContent        = "41504653-0000-11AA-AA11-00306543ECAC"
	darwinAPFSContainerContent     = "EF57347C-0000-11AA-AA11-00306543ECAC"
	darwinAPFSPhysicalStoreContent = "7C3457EF-0000-11AA-AA11-00306543ECAC"
)

type darwinAPFSStoreEnumerator interface {
	PhysicalStoresForBSDName(context.Context, string) ([]string, bool, bool, error)
}

type darwinAPFSRegistry interface {
	ConformsTo(uint32, string) (bool, error)
	Parents(context.Context, uint32) ([]uint32, error)
	BSDName(uint32) (string, error)
	Content(uint32) (string, error)
	Release(uint32) error
}

// PhysicalStoresForBSDName resolves the APFS volume named by a mounted BSD
// device to every IOMedia parent of AppleAPFSContainerScheme. Store names are
// temporary navigation handles only; they are never treated as hardware IDs.
func (darwinNativeRegistryInspector) PhysicalStoresForBSDName(
	ctx context.Context,
	volumeBSDName string,
) (stores []string, isAPFS bool, complete bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, false, err
	}
	if !validDarwinBSDName(volumeBSDName) {
		return nil, false, false, errors.New("nombre BSD de volumen APFS inválido")
	}

	api, err := loadDarwinStorageAPI()
	if err != nil {
		return nil, false, false, err
	}
	session := api.sessionCreate(0)
	if session == 0 {
		return nil, false, false, errors.New("Disk Arbitration no pudo crear una sesión APFS")
	}
	defer api.cfRelease(session)

	media, err := api.mediaForBSDName(session, volumeBSDName)
	if err != nil {
		return nil, false, false, err
	}
	defer func() {
		if releaseErr := api.releaseObject(media); releaseErr != nil && err == nil {
			err = releaseErr
			complete = false
			stores = nil
		}
	}()

	stores, isAPFS, err = enumerateDarwinAPFSPhysicalStoreBSDNames(ctx, api, media)
	if err != nil {
		return nil, isAPFS, false, err
	}
	if !isAPFS {
		return []string{}, false, true, nil
	}
	return stores, true, true, nil
}

func (api *darwinStorageAPI) Release(object uint32) error {
	return api.releaseObject(object)
}

func (api *darwinStorageAPI) ConformsTo(entry uint32, class string) (bool, error) {
	if entry == 0 || class == "" || api.objectConformsTo == nil {
		return false, errors.New("IOKit no pudo validar la clase del objeto")
	}
	className := append([]byte(class), 0)
	matches := api.objectConformsTo(entry, &className[0]) != 0
	// Keep the C string alive until IOObjectConformsTo returns.
	runtime.KeepAlive(className)
	return matches, nil
}

func (api *darwinStorageAPI) Parents(ctx context.Context, entry uint32) (parents []uint32, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if entry == 0 || api.parentIterator == nil || api.iteratorNext == nil {
		return nil, errors.New("IOKit no pudo crear el iterador de padres")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	plane := append([]byte(darwinIOServicePlane), 0)
	var iterator uint32
	if result := api.parentIterator(entry, &plane[0], &iterator); result != 0 || iterator == 0 {
		if iterator != 0 {
			_ = api.releaseObject(iterator)
		}
		return nil, errors.New("IOKit no pudo enumerar los padres del objeto")
	}
	defer func() {
		if releaseErr := api.releaseObject(iterator); releaseErr != nil && err == nil {
			err = releaseErr
			_ = releaseDarwinAPFSObjects(api, parents)
			parents = nil
		}
	}()

	for {
		if contextErr := ctx.Err(); contextErr != nil {
			_ = releaseDarwinAPFSObjects(api, parents)
			parents = nil
			return nil, contextErr
		}
		parent := api.iteratorNext(iterator)
		if parent == 0 {
			break
		}
		if len(parents) >= maxDarwinAPFSParents {
			_ = api.releaseObject(parent)
			_ = releaseDarwinAPFSObjects(api, parents)
			parents = nil
			return nil, errors.New("IOKit excedió el límite de padres APFS")
		}
		parents = append(parents, parent)
	}
	return parents, nil
}

func (api *darwinStorageAPI) BSDName(entry uint32) (string, error) {
	name, err := api.stringProperty(entry, "BSD Name")
	if err != nil {
		return "", err
	}
	if !validDarwinBSDName(name) {
		return "", errors.New("IOKit devolvió un BSD Name inválido")
	}
	return name, nil
}

func (api *darwinStorageAPI) Content(entry uint32) (string, error) {
	return api.stringProperty(entry, "Content")
}

// stringProperty reads a direct IOKit string property and requires a real
// CFString. The fixed buffer is deliberately bounded; CFStringGetCString
// returns false rather than silently accepting a truncated value.
func (api *darwinStorageAPI) stringProperty(entry uint32, propertyName string) (string, error) {
	if entry == 0 || propertyName == "" || api.registryCreateCFProp == nil ||
		api.cfStringCreate == nil || api.cfStringGetCString == nil ||
		api.cfGetTypeID == nil || api.cfStringGetTypeID == nil || api.cfRelease == nil {
		return "", errors.New("Core Foundation no puede leer la propiedad de IOKit")
	}
	keyBytes := append([]byte(propertyName), 0)
	key := api.cfStringCreate(0, &keyBytes[0], darwinCFStringEncodingUTF8)
	runtime.KeepAlive(keyBytes)
	if key == 0 {
		return "", fmt.Errorf("Core Foundation no pudo crear la clave %s", propertyName)
	}
	defer api.cfRelease(key)

	property := api.registryCreateCFProp(entry, key, 0, 0)
	if property == 0 {
		return "", fmt.Errorf("IOKit no publicó la propiedad %s", propertyName)
	}
	defer api.cfRelease(property)

	stringTypeID := api.cfStringGetTypeID()
	if stringTypeID == 0 || api.cfGetTypeID(property) != stringTypeID {
		return "", fmt.Errorf("la propiedad %s no es CFString", propertyName)
	}

	buffer := make([]byte, 256)
	if api.cfStringGetCString(property, &buffer[0], int64(len(buffer)), darwinCFStringEncodingUTF8) == 0 {
		return "", fmt.Errorf("la propiedad %s no pudo convertirse sin truncamiento", propertyName)
	}
	runtime.KeepAlive(buffer)
	terminator := strings.IndexByte(string(buffer), 0)
	if terminator <= 0 {
		return "", fmt.Errorf("la propiedad %s está vacía o no termina correctamente", propertyName)
	}
	return string(buffer[:terminator]), nil
}

func enumerateDarwinAPFSPhysicalStoreBSDNames(
	ctx context.Context,
	registry darwinAPFSRegistry,
	media uint32,
) (names []string, isAPFS bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if registry == nil || media == 0 {
		return nil, false, errors.New("objeto APFS o adaptador IOKit inválido")
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	owned := make([]uint32, 0, 8)
	defer func() {
		for index := len(owned) - 1; index >= 0; index-- {
			if releaseErr := registry.Release(owned[index]); releaseErr != nil && err == nil {
				err = releaseErr
				names = nil
			}
		}
	}()

	isSnapshot, err := registry.ConformsTo(media, "AppleAPFSSnapshot")
	if err != nil {
		return nil, false, err
	}
	volume := media
	if isSnapshot {
		if contentErr := requireDarwinAPFSContent(registry, media, darwinAPFSVolumeContent, "snapshot APFS"); contentErr != nil {
			return nil, true, contentErr
		}
		foundVolume := false
		for depth := 0; depth < maxDarwinAPFSRegistryDepth; depth++ {
			if err := ctx.Err(); err != nil {
				return nil, true, err
			}
			parent, parentErr := darwinAPFSRequireOneParent(ctx, registry, volume)
			if parentErr != nil {
				return nil, true, parentErr
			}
			owned = append(owned, parent)
			volume = parent
			found, classErr := registry.ConformsTo(volume, "AppleAPFSVolume")
			if classErr != nil {
				return nil, true, classErr
			}
			if found {
				foundVolume = true
				break
			}
		}
		if !foundVolume {
			return nil, true, errors.New("el snapshot APFS no tiene un volumen padre resoluble")
		}
	} else {
		isVolume, classErr := registry.ConformsTo(media, "AppleAPFSVolume")
		if classErr != nil {
			return nil, false, classErr
		}
		if !isVolume {
			return nil, false, nil
		}
	}
	isAPFS = true
	if contentErr := requireDarwinAPFSContent(registry, volume, darwinAPFSVolumeContent, "volumen APFS"); contentErr != nil {
		return nil, true, contentErr
	}

	container, err := darwinAPFSRequireOneParent(ctx, registry, volume)
	if err != nil {
		return nil, true, err
	}
	owned = append(owned, container)
	isContainer, err := registry.ConformsTo(container, "AppleAPFSContainer")
	if err != nil || !isContainer {
		return nil, true, errors.New("la jerarquía APFS no contiene AppleAPFSContainer")
	}

	containerMedia, err := darwinAPFSRequireOneParent(ctx, registry, container)
	if err != nil {
		return nil, true, err
	}
	owned = append(owned, containerMedia)
	isMedia, err := registry.ConformsTo(containerMedia, "IOMedia")
	if err != nil || !isMedia {
		return nil, true, errors.New("la referencia del contenedor APFS no es IOMedia")
	}
	if contentErr := requireDarwinAPFSContent(registry, containerMedia, darwinAPFSContainerContent, "IOMedia de referencia del contenedor APFS"); contentErr != nil {
		return nil, true, contentErr
	}

	scheme, err := darwinAPFSRequireOneParent(ctx, registry, containerMedia)
	if err != nil {
		return nil, true, err
	}
	owned = append(owned, scheme)
	isScheme, err := registry.ConformsTo(scheme, "AppleAPFSContainerScheme")
	if err != nil || !isScheme {
		return nil, true, errors.New("la jerarquía APFS no contiene AppleAPFSContainerScheme")
	}

	stores, err := registry.Parents(ctx, scheme)
	if err != nil {
		return nil, true, err
	}
	owned = append(owned, stores...)
	if len(stores) == 0 {
		return nil, true, errors.New("AppleAPFSContainerScheme no expuso Physical Stores")
	}

	seen := make(map[string]struct{}, len(stores))
	names = make([]string, 0, len(stores))
	for _, store := range stores {
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		isStoreMedia, classErr := registry.ConformsTo(store, "IOMedia")
		if classErr != nil || !isStoreMedia {
			return nil, true, errors.New("un Physical Store APFS no es IOMedia")
		}
		if contentErr := requireDarwinAPFSContent(registry, store, darwinAPFSPhysicalStoreContent, "Physical Store APFS"); contentErr != nil {
			return nil, true, contentErr
		}
		name, nameErr := registry.BSDName(store)
		if nameErr != nil {
			return nil, true, nameErr
		}
		if _, exists := seen[name]; exists {
			return nil, true, errors.New("IOKit devolvió nombres BSD duplicados para Physical Stores APFS")
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, true, nil
}

func requireDarwinAPFSContent(registry darwinAPFSRegistry, entry uint32, expected, layer string) error {
	content, err := registry.Content(entry)
	if err != nil {
		return fmt.Errorf("%s: no se pudo leer Content: %w", layer, err)
	}
	if !strings.EqualFold(content, expected) {
		return fmt.Errorf("%s: Content inesperado %q", layer, content)
	}
	return nil
}

func darwinAPFSRequireOneParent(ctx context.Context, registry darwinAPFSRegistry, entry uint32) (uint32, error) {
	parents, err := registry.Parents(ctx, entry)
	if err != nil {
		return 0, err
	}
	if len(parents) != 1 {
		if releaseErr := releaseDarwinAPFSObjects(registry, parents); releaseErr != nil {
			return 0, releaseErr
		}
		return 0, errors.New("la jerarquía APFS no tiene exactamente un padre en este nivel")
	}
	return parents[0], nil
}

func releaseDarwinAPFSObjects(registry darwinAPFSRegistry, objects []uint32) error {
	var releaseFailed bool
	for index := len(objects) - 1; index >= 0; index-- {
		if err := registry.Release(objects[index]); err != nil {
			releaseFailed = true
		}
	}
	if releaseFailed {
		return fmt.Errorf("IOKit no pudo liberar una o más referencias APFS")
	}
	return nil
}
