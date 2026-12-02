package smartreport

import (
	"encoding/binary"
	"fmt"
	"time"
)

const ATASmartDataSize = 512

type ataSmartAttribute struct {
	id      int
	flags   uint16
	current int
	worst   int
}

func ParseATASmartData(data, thresholds []byte) (Report, error) {
	if err := validateATASmartStructure(data, "atributos"); err != nil {
		return Report{}, err
	}
	revision := binary.LittleEndian.Uint16(data[:2])
	attributes, err := parseATASmartAttributes(data)
	if err != nil {
		return Report{}, err
	}

	thresholdsAvailable := len(thresholds) != 0
	thresholdByID := map[int]int{}
	if thresholdsAvailable {
		if err := validateATASmartStructure(thresholds, "umbrales"); err != nil {
			return Report{}, err
		}
		if binary.LittleEndian.Uint16(thresholds[:2]) != revision {
			return Report{}, fmt.Errorf("las revisiones de los datos y umbrales ATA SMART no coinciden")
		}
		thresholdByID, err = parseATASmartThresholds(thresholds)
		if err != nil {
			return Report{}, err
		}
	}

	available := true
	report := Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   time.Now().UTC(),
		Status:        StatusUnknown,
		Device:        Device{Type: "disk", Protocol: "ATA"},
		Source: Source{
			Provider:           "macOS IOKit ATA",
			ExitStatusDecoded:  []string{},
			JSONFormatMajor:    0,
			JSONFormatMinor:    0,
		},
		SMARTAvailable:          &available,
		ATAAttributeAlerts:      []AttributeAlert{},
		ATAThresholdsAvailable:  thresholdsAvailable,
		Findings:                []Finding{},
		ToolInvoked:             false,
		MutationsApplied:        false,
		ScopeNote:               "Lectura local solicitada por el técnico mediante la interfaz pública ATA SMART de macOS. SOPTRAZ leyó únicamente los datos SMART y, cuando estuvo disponible, sus umbrales; no ejecutó smartctl ni inició pruebas.",
		PrivacyNote:             "No se exportan el nombre BSD, número de serie, modelo, firmware, WWN ni identificadores de hardware. La captura cruda no se persiste automáticamente.",
	}
	report.HealthDataAvailable = len(attributes) > 0
	for _, attribute := range attributes {
		threshold, ok := thresholdByID[attribute.id]
		if !ok || threshold == 0 {
			continue
		}
		current := attribute.current
		worst := attribute.worst
		thresholdValue := threshold
		switch {
		case current <= threshold:
			severity := "warning"
			if attribute.flags&0x0001 != 0 {
				severity = "critical"
			}
			report.addAttributeAlert(attribute.id, "", &current, &worst, &thresholdValue, "umbral actual alcanzado", severity)
		case worst <= threshold:
			report.addAttributeAlert(attribute.id, "", &current, &worst, &thresholdValue, "umbral histórico superado", "warning")
		}
	}

	if len(attributes) == 0 {
		report.addFinding("ata_smart_attributes_missing", "unknown", "Tabla de atributos SMART vacía", "La lectura no contiene atributos ATA activos; no se puede evaluar la salud del dispositivo.")
	}
	if !thresholdsAvailable {
		report.addFinding("ata_smart_thresholds_unavailable", "unknown", "Umbrales ATA no disponibles", "macOS permitió leer los atributos, pero no devolvió la estructura de umbrales. No se infiere que los atributos estén dentro de sus límites.")
	}
	report.addFinding("ata_smart_overall_status_not_queried", "unknown", "Estado SMART general no consultado", "Esta captura utiliza exclusivamente SMARTReadData y SMARTReadDataThresholds. No consulta SMARTReturnStatus ni realiza una prueba; por eso SOPTRAZ no declara el disco saludable.")
	report.PreservationPlan = BuildPreservationPlan(report)
	return report, nil
}

func validateATASmartStructure(data []byte, label string) error {
	if len(data) != ATASmartDataSize {
		return fmt.Errorf("la estructura ATA SMART de %s debe medir exactamente %d bytes", label, ATASmartDataSize)
	}
	var checksum byte
	for _, value := range data {
		checksum += value
	}
	if checksum != 0 {
		return fmt.Errorf("checksum ATA SMART inválido en la estructura de %s", label)
	}
	if binary.LittleEndian.Uint16(data[:2]) == 0 {
		return fmt.Errorf("revisión ATA SMART inválida en la estructura de %s", label)
	}
	return nil
}

func parseATASmartAttributes(data []byte) ([]ataSmartAttribute, error) {
	attributes := make([]ataSmartAttribute, 0, 30)
	seen := make(map[int]struct{}, 30)
	for index := 0; index < 30; index++ {
		offset := 2 + index*12
		entry := data[offset : offset+12]
		id := int(entry[0])
		if id == 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			return nil, fmt.Errorf("la tabla ATA SMART contiene el atributo duplicado %d", id)
		}
		seen[id] = struct{}{}
		attributes = append(attributes, ataSmartAttribute{
			id:      id,
			flags:   binary.LittleEndian.Uint16(entry[1:3]),
			current: int(entry[3]),
			worst:   int(entry[4]),
		})
	}
	return attributes, nil
}

func parseATASmartThresholds(data []byte) (map[int]int, error) {
	thresholds := make(map[int]int, 30)
	for index := 0; index < 30; index++ {
		offset := 2 + index*12
		entry := data[offset : offset+12]
		id := int(entry[0])
		if id == 0 {
			continue
		}
		if _, exists := thresholds[id]; exists {
			return nil, fmt.Errorf("la tabla de umbrales ATA SMART contiene el atributo duplicado %d", id)
		}
		thresholds[id] = int(entry[1])
	}
	return thresholds, nil
}
