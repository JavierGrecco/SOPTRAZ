package windowsstartup

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

const (
	MaxStartupManifestBytes        = 2 << 20
	MaxStartupManifestDepth        = 64
	MaxStartupManifestDeclarations = 128

	packageManifestNamespace = "http://schemas.microsoft.com/appx/manifest/foundation/windows10"
	uap5StartupNamespace     = "http://schemas.microsoft.com/appx/manifest/uap/windows10/5"
	desktopStartupNamespace  = "http://schemas.microsoft.com/appx/manifest/desktop/windows10"
)

var (
	ErrStartupManifestTooLarge = errors.New("startup manifest exceeds the size limit")
	ErrStartupManifestInvalid  = errors.New("startup manifest is invalid or unsupported")
	ErrStartupManifestTooDeep  = errors.New("startup manifest exceeds the nesting limit")
	ErrStartupManifestTooMany  = errors.New("startup manifest exceeds the declaration limit")
	ErrStartupManifestDTD      = errors.New("startup manifest directives are not accepted")
)

// StartupTaskDeclaration is manifest metadata only. DeclaredEnabled records
// the literal Enabled attribute when present; it is never an effective state.
type StartupTaskDeclaration struct {
	Namespace       string
	TaskID          string
	DisplayName     string
	DeclaredEnabled *bool
}

type startupExtensionFrame struct {
	depth     int
	namespace string
}

// ParseStartupTaskDeclarations extracts only windows.startupTask declarations
// from AppxManifest.xml. It does not infer runtime state or execute package code.
func ParseStartupTaskDeclarations(manifest []byte) ([]StartupTaskDeclaration, error) {
	if len(manifest) == 0 {
		return nil, ErrStartupManifestInvalid
	}
	if len(manifest) > MaxStartupManifestBytes {
		return nil, ErrStartupManifestTooLarge
	}

	decoder := xml.NewDecoder(bytes.NewReader(manifest))
	decoder.Strict = true
	stack := make([]xml.Name, 0, 16)
	declarations := make([]StartupTaskDeclaration, 0, 4)
	var active *startupExtensionFrame
	rootSeen := false
	rootClosed := false
	rootNamespace := ""

	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrStartupManifestInvalid, err)
		}

		switch item := token.(type) {
		case xml.StartElement:
			depth := len(stack) + 1
			if depth > MaxStartupManifestDepth {
				return nil, ErrStartupManifestTooDeep
			}
			if !rootSeen {
				rootSeen = true
				if item.Name.Local != "Package" || item.Name.Space != packageManifestNamespace {
					return nil, ErrStartupManifestInvalid
				}
				rootNamespace = item.Name.Space
			} else if rootClosed {
				return nil, ErrStartupManifestInvalid
			}

			if depth == 5 && isPackageExtensionsPath(stack, rootNamespace) && item.Name.Local == "Extension" && isSupportedStartupNamespace(item.Name.Space) {
				if category, ok := unqualifiedAttribute(item.Attr, "Category"); ok && category == "windows.startupTask" {
					active = &startupExtensionFrame{depth: depth, namespace: item.Name.Space}
				}
			}

			if active != nil && depth == active.depth+1 && item.Name.Local == "StartupTask" && item.Name.Space == active.namespace {
				declaration, parseErr := parseStartupTaskElement(item, active.namespace)
				if parseErr != nil {
					return nil, parseErr
				}
				if len(declarations) >= MaxStartupManifestDeclarations {
					return nil, ErrStartupManifestTooMany
				}
				declarations = append(declarations, declaration)
			}
			stack = append(stack, item.Name)

		case xml.EndElement:
			if len(stack) == 0 {
				return nil, ErrStartupManifestInvalid
			}
			if active != nil && len(stack) == active.depth && item.Name.Local == "Extension" && item.Name.Space == active.namespace {
				active = nil
			}
			if len(stack) == 1 && stack[0].Local == "Package" {
				rootClosed = true
			}
			stack = stack[:len(stack)-1]

		case xml.CharData:
			if len(stack) == 0 && strings.TrimSpace(string(item)) != "" {
				return nil, ErrStartupManifestInvalid
			}

		case xml.Directive:
			// No DTDs, custom entities, or external declarations are needed here.
			return nil, ErrStartupManifestDTD

		case xml.ProcInst:
			if item.Target != "xml" || rootSeen {
				return nil, ErrStartupManifestInvalid
			}
		}
	}

	if !rootSeen || !rootClosed || len(stack) != 0 {
		return nil, ErrStartupManifestInvalid
	}
	return declarations, nil
}

func isPackageExtensionsPath(stack []xml.Name, packageNamespace string) bool {
	return len(stack) == 4 &&
		stack[0].Local == "Package" && stack[0].Space == packageNamespace &&
		stack[1].Local == "Applications" && stack[1].Space == packageNamespace &&
		stack[2].Local == "Application" && stack[2].Space == packageNamespace &&
		stack[3].Local == "Extensions" && stack[3].Space == packageNamespace
}

func isSupportedStartupNamespace(namespace string) bool {
	return namespace == uap5StartupNamespace || namespace == desktopStartupNamespace
}

func unqualifiedAttribute(attributes []xml.Attr, local string) (string, bool) {
	for _, attribute := range attributes {
		if attribute.Name.Space == "" && attribute.Name.Local == local {
			return attribute.Value, true
		}
	}
	return "", false
}

func parseStartupTaskElement(element xml.StartElement, namespace string) (StartupTaskDeclaration, error) {
	taskID, ok := unqualifiedAttribute(element.Attr, "TaskId")
	if !ok {
		return StartupTaskDeclaration{}, fmt.Errorf("%w: StartupTask has no TaskId", ErrStartupManifestInvalid)
	}
	if err := validateManifestAttribute(taskID, 32767, true); err != nil {
		return StartupTaskDeclaration{}, fmt.Errorf("%w: invalid TaskId", ErrStartupManifestInvalid)
	}

	declaration := StartupTaskDeclaration{Namespace: namespace, TaskID: taskID}
	if displayName, present := unqualifiedAttribute(element.Attr, "DisplayName"); present {
		if displayName == "" {
			return StartupTaskDeclaration{}, fmt.Errorf("%w: invalid DisplayName", ErrStartupManifestInvalid)
		}
		if err := validateManifestAttribute(displayName, 256, false); err != nil {
			return StartupTaskDeclaration{}, fmt.Errorf("%w: invalid DisplayName", ErrStartupManifestInvalid)
		}
		declaration.DisplayName = displayName
	}
	if enabled, present := unqualifiedAttribute(element.Attr, "Enabled"); present {
		var value bool
		switch strings.ToLower(strings.TrimSpace(enabled)) {
		case "true", "1":
			value = true
		case "false", "0":
			value = false
		default:
			return StartupTaskDeclaration{}, fmt.Errorf("%w: invalid Enabled attribute", ErrStartupManifestInvalid)
		}
		declaration.DeclaredEnabled = &value
	}
	return declaration, nil
}

func validateManifestAttribute(value string, maxRunes int, required bool) error {
	if required && (value == "" || strings.TrimSpace(value) != value) {
		return ErrStartupManifestInvalid
	}
	count := 0
	for _, character := range value {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return ErrStartupManifestInvalid
		}
		count++
		if count > maxRunes {
			return ErrStartupManifestInvalid
		}
	}
	return nil
}
