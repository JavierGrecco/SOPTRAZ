package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/recoveryplan"
)

func runRecoveryPlan(args []string, stdout, stderr io.Writer) int {
	inputPath := ""
	jsonOutput := false
	seen := map[string]bool{}
	for index := 1; index < len(args); index++ {
		switch args[index] {
		case "--input":
			if seen["--input"] || index+1 >= len(args) || args[index+1] == "" {
				fmt.Fprintln(stderr, "falta un archivo válido para --input")
				fmt.Fprintln(stderr, "uso: soptraz recovery-plan --input plan-rescate.json [--json]")
				return 2
			}
			seen["--input"] = true
			inputPath = args[index+1]
			index++
		case "--json":
			if seen["--json"] {
				fmt.Fprintln(stderr, "opción repetida: --json")
				return 2
			}
			seen["--json"] = true
			jsonOutput = true
		default:
			fmt.Fprintf(stderr, "opción no reconocida para recovery-plan: %s\n", args[index])
			fmt.Fprintln(stderr, "uso: soptraz recovery-plan --input plan-rescate.json [--json]")
			return 2
		}
	}
	if inputPath == "" {
		fmt.Fprintln(stderr, "falta --input con un plan de rescate en JSON")
		fmt.Fprintln(stderr, "uso: soptraz recovery-plan --input plan-rescate.json [--json]")
		return 2
	}

	raw, err := readRecoveryPlanFile(inputPath)
	if err != nil {
		fmt.Fprintf(stderr, "no se pudo leer el plan de rescate: %v\n", err)
		return 1
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var request recoveryplan.Request
	if err := decoder.Decode(&request); err != nil {
		fmt.Fprintf(stderr, "plan de rescate inválido: %v\n", err)
		return 1
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		fmt.Fprintln(stderr, "plan de rescate inválido: debe contener un único documento JSON")
		return 1
	}

	plan := recoveryplan.Build(request)
	if jsonOutput {
		if code := writeJSON(stdout, plan); code != 0 {
			return code
		}
	} else {
		writeRecoveryPlanText(stdout, plan)
	}
	if plan.Status == recoveryplan.StatusBlocked {
		return 1
	}
	return 0
}

func readRecoveryPlanFile(path string) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.Mode().IsRegular() {
		return nil, fmt.Errorf("el plan debe ser un archivo regular, no un enlace ni archivo especial")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return nil, fmt.Errorf("la identidad del plan cambió durante la apertura")
	}
	raw, err := io.ReadAll(io.LimitReader(file, contracts.MaxDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > contracts.MaxDocumentBytes {
		return nil, fmt.Errorf("el plan supera el límite de %d bytes", contracts.MaxDocumentBytes)
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(opened, after) || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return nil, fmt.Errorf("el plan cambió durante la lectura")
	}
	return raw, nil
}

func writeRecoveryPlanText(w io.Writer, plan recoveryplan.Plan) {
	fmt.Fprintln(w, "PREVALIDACIÓN DE RESCATE DE DISCO")
	fmt.Fprintf(w, "Estado: %s\n", recoveryPlanStatusText(plan.Status))
	if plan.Mode != "" {
		fmt.Fprintf(w, "Modo: %s\n", plan.Mode)
	}
	if plan.RequiredFreeBytes > 0 {
		fmt.Fprintf(w, "Espacio requerido estimado: %d bytes\n", plan.RequiredFreeBytes)
		fmt.Fprintf(w, "Reserva de seguridad calculada: %d bytes (máximo entre 1 GiB y 1%% del origen)\n", plan.SafetyReserveBytes)
		fmt.Fprintf(w, "Espacio libre declarado: %d bytes (no medido por SOPTRAZ)\n", plan.DeclaredAvailableBytes)
	}
	fmt.Fprintln(w, "Identidad nativa de discos verificada: no")
	fmt.Fprintln(w, "Ejecución GNU ddrescue: deshabilitada")
	for _, finding := range plan.Findings {
		fmt.Fprintf(w, "  [%s] %s: %s\n", strings.ToUpper(finding.Severity), finding.Code, finding.Message)
	}
	fmt.Fprintln(w, plan.ScopeNote)
	fmt.Fprintln(w, "Herramienta invocada: no | Cambios aplicados: no")
}

func recoveryPlanStatusText(status string) string {
	if status == recoveryplan.StatusBlocked {
		return "BLOQUEADO: corregir las condiciones indicadas"
	}
	return "REQUIERE REVISIÓN NATIVA: no autoriza iniciar ni reanudar"
}
