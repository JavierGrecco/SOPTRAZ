package windowsoptimize

import (
	"strings"
	"unicode"
	"unicode/utf16"
)

const (
	maxServiceDependencies        = 128
	maxServiceDependencyNameUnits = 256
	maxServiceDependencyUnits     = 4 * 1024
)

func parseServiceDependencyMultiSZ(units []uint16) ([]string, bool) {
	if len(units) < 2 || len(units) > maxServiceDependencyUnits {
		return nil, false
	}
	if units[0] == 0 {
		if units[1] == 0 {
			return []string{}, true
		}
		return nil, false
	}

	result := make([]string, 0, 4)
	for index := 0; index < len(units); {
		start := index
		for index < len(units) && units[index] != 0 {
			index++
		}
		if index == len(units) {
			return nil, false
		}
		nameUnits := units[start:index]
		if len(nameUnits) == 0 || len(nameUnits) > maxServiceDependencyNameUnits || len(result) >= maxServiceDependencies {
			return nil, false
		}
		for offset := 0; offset < len(nameUnits); offset++ {
			unit := nameUnits[offset]
			switch {
			case unit >= 0xD800 && unit <= 0xDBFF:
				if offset+1 >= len(nameUnits) || nameUnits[offset+1] < 0xDC00 || nameUnits[offset+1] > 0xDFFF {
					return nil, false
				}
				offset++
			case unit >= 0xDC00 && unit <= 0xDFFF:
				return nil, false
			}
		}
		name := string(utf16.Decode(nameUnits))
		if name == "" || strings.TrimSpace(name) != name || name == "+" {
			return nil, false
		}
		for _, character := range name {
			if unicode.IsControl(character) {
				return nil, false
			}
		}
		result = append(result, name)
		index++ // Consume the separator after this dependency.
		if index < len(units) && units[index] == 0 {
			return result, true
		}
	}
	return nil, false
}
