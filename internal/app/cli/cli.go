package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/JavierGrecco/SOPTRAZ/internal/buildinfo"
	"github.com/JavierGrecco/SOPTRAZ/internal/contracts"
	"github.com/JavierGrecco/SOPTRAZ/internal/diagnostics"
	"github.com/JavierGrecco/SOPTRAZ/internal/modules/artifact"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/host"
	"github.com/JavierGrecco/SOPTRAZ/internal/platform/trustedtime"
)

func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeUsage(stdout)
		return 0
	}
	switch args[0] {
	case "help", "--help", "-h":
		writeUsage(stdout)
		return 0
	case "version":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--json") {
			fmt.Fprintln(stderr, "uso: soptraz version [--json]")
			return 2
		}
		if len(args) == 2 {
			return writeJSON(stdout, buildinfo.Info())
		}
		fmt.Fprintf(stdout, "SOPTRAZ %s\n", buildinfo.Version)
		return 0
	case "host-info":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--json") {
			fmt.Fprintln(stderr, "uso: soptraz host-info [--json]")
			return 2
		}
		info := host.Current()
		if len(args) == 2 {
			return writeJSON(stdout, map[string]string{
				"os":           info.OS,
				"architecture": info.Architecture,
				"go_version":   info.GoVersion,
			})
		}
		fmt.Fprintf(stdout, "Sistema: %s\nArquitectura: %s\nRuntime: %s\n", info.OS, info.Architecture, info.GoVersion)
		return 0
	case "device-profile":
		return runDeviceProfile(args, stdout, stderr)
	case "device-errors-report":
		return runDeviceErrorsReport(args, stdout, stderr)
	case "event-log-report":
		return runEventLogReport(args, stdout, stderr)
	case "system-report":
		return runSystemReport(args, stdout, stderr)
	case "process-report":
		return runProcessReport(args, stdout, stderr)
	case "process-activity-report":
		return runProcessActivityReport(args, stdout, stderr)
	case "system-activity-report":
		return runSystemActivityReport(args, stdout, stderr)
	case "service-report":
		return runServiceReport(args, stdout, stderr)
	case "windows-optimization-report":
		return runWindowsOptimizationReport(args, stdout, stderr)
	case "windows-startup-report":
		return runWindowsStartupReport(args, stdout, stderr)
	case "windows-software-inventory":
		return runWindowsSoftwareInventory(args, stdout, stderr)
	case "windows-installer-candidates":
		return runWindowsInstallerCandidates(args, stdout, stderr)
	case "windows-migration-inventory":
		return runWindowsMigrationInventory(args, stdout, stderr)
	case "windows-migration-capture":
		return runWindowsMigrationCapture(args, stdout, stderr)
	case "windows-migration-plan":
		return runWindowsMigrationPlan(args, stdout, stderr)
	case "windows-offline-discovery":
		return runWindowsOfflineDiscovery(args, stdout, stderr)
	case "windows-driver-backup":
		return runWindowsDriverBackup(args, stdout, stderr)
	case "windows-driver-restore":
		return runWindowsDriverRestore(args, stdout, stderr)
	case "windows-driver-restore-offline":
		return runWindowsDriverRestoreOffline(args, stdout, stderr)
	case "windows-offline-metadata":
		return runWindowsOfflineMetadata(args, stdout, stderr)
	case "windows-offline-evtx-probe":
		return runWindowsOfflineEVTXProbe(args, stdout, stderr)
	case "windows-offline-evtx":
		return runWindowsOfflineEVTX(args, stdout, stderr)
	case "cleanup-report":
		return runCleanupReport(args, stdout, stderr)
	case "security-posture-report":
		return runSecurityPostureReport(args, stdout, stderr)
	case "security-evidence-report":
		return runSecurityEvidenceReport(args, stdout, stderr)
	case "battery-report":
		return runBatteryReport(args, stdout, stderr)
	case "thermal-report":
		return runThermalReport(args, stdout, stderr)
	case "graphics-report":
		return runGraphicsReport(args, stdout, stderr)
	case "pc-check":
		return runPCCheck(args, stdout, stderr)
	case "telemetry":
		return runTelemetry(args, stdout, stderr)
	case "storage-report":
		return runStorageReport(args, stdout, stderr)
	case "scsi-vpd-report":
		return runSCSIVPDReport(args, stdout, stderr)
	case "recovery-plan":
		return runRecoveryPlan(args, stdout, stderr)
	case "rescue-readiness":
		return runRescueReadiness(args, stdout, stderr)
	case "disk-inventory":
		return runDiskInventory(args, stdout, stderr)
	case "disk-list":
		return runDiskList(args, stdout, stderr)
	case "disk-partitions":
		return runDiskPartitions(args, stdout, stderr)
	case "partition-plan":
		return runPartitionPlan(args, stdout, stderr)
	case "partition-backup":
		return runPartitionBackup(args, stdout, stderr)
	case "partition-compare":
		return runPartitionCompare(args, stdout, stderr)
	case "ntfs-scan":
		return runNTFSScan(args, stdout, stderr)
	case "ntfs-evidence-report":
		return runNTFSEvidenceReport(args, stdout, stderr)
	case "ntfs-usn-scan":
		return runNTFSUSNScan(args, stdout, stderr)
	case "ntfs-log-scan":
		return runNTFSLogScan(args, stdout, stderr)
	case "ntfs-copy":
		return runNTFSCopy(args, stdout, stderr)
	case "ntfs-scan-partition":
		return runNTFSPhysicalScan(args, stdout, stderr)
	case "ntfs-copy-partition":
		return runNTFSPhysicalCopy(args, stdout, stderr)
	case "rescue-console":
		return runRescueConsole(args, stdout, stderr)
	case "field-rescue-case":
		return runFieldRescueCase(args, stdout, stderr)
	case "uefi-boot-report":
		return runUEFIBootReport(args, stdout, stderr)
	case "dns-test":
		return runDNSTest(args, stdout, stderr)
	case "network-test":
		return runNetworkTest(args, stdout, stderr)
	case "time-status":
		return runTimeStatus(args, stdout, stderr)
	case "diagnostics-path":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "uso: soptraz diagnostics-path")
			return 2
		}
		directory, err := diagnostics.DefaultDirectory()
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo resolver la carpeta de diagnósticos: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Carpeta de informes técnicos: %s\n", directory)
		return 0
	case "validate":
		if len(args) != 3 {
			fmt.Fprintln(stderr, "uso: soptraz validate <manifest|action|intervention|event|checkpoint|artifact|process-profile|tool-pack|disk-inventory-report|disk-partitions-inventory|disk-enumeration|partition-plan|ntfs-evidence-report|organization-security-profile|risk-override-authorization> <archivo.json>")
			return 2
		}
		raw, err := readContractFile(args[2])
		if err != nil {
			fmt.Fprintf(stderr, "no se pudo leer el contrato: %v\n", err)
			return 1
		}
		if err := contracts.ValidateDocument(args[1], raw); err != nil {
			fmt.Fprintf(stderr, "contrato inválido: %v\n", err)
			return 1
		}
		if args[1] == "artifact" {
			var descriptor artifact.Descriptor
			if err := json.Unmarshal(raw, &descriptor); err != nil {
				fmt.Fprintf(stderr, "descriptor de artefacto inválido: %v\n", err)
				return 1
			}
			if err := descriptor.Validate(); err != nil {
				fmt.Fprintf(stderr, "descriptor de artefacto inválido: %v\n", err)
				return 1
			}
		}
		fmt.Fprintf(stdout, "Contrato %s válido: %s\n", args[1], args[2])
		return 0
	default:
		fmt.Fprintf(stderr, "comando desconocido: %s\n\n", args[0])
		writeUsage(stderr)
		return 2
	}
}

const timeStatusNote = "Diagnóstico local de solo lectura. No modifica el equipo. No es evidencia temporal criptográfica, no valida expiración TUF y no autoriza el catálogo offline."

func runTimeStatus(args []string, stdout, stderr io.Writer) int {
	return runTimeStatusWithProvider(args, stdout, stderr, trustedtime.NewSystemTimeDiagnosticsProvider())
}

func runTimeStatusWithProvider(
	args []string,
	stdout, stderr io.Writer,
	provider trustedtime.SystemTimeDiagnosticsProvider,
) int {
	if len(args) > 2 || (len(args) == 2 && args[1] != "--json") {
		fmt.Fprintln(stderr, "uso: soptraz time-status [--json]")
		return 2
	}
	if provider == nil {
		fmt.Fprintln(stderr, "no se pudo obtener el diagnóstico del reloj del sistema")
		return 1
	}

	diagnostics, err := provider.Observe(context.Background())
	status := "available"
	if errors.Is(err, trustedtime.ErrSystemTimeDiagnosticsUnavailable) {
		status = "unavailable"
	} else if err != nil {
		fmt.Fprintln(stderr, "no se pudo obtener el diagnóstico del reloj del sistema")
		return 1
	}

	canonical, err := diagnostics.Canonical()
	if err != nil {
		fmt.Fprintln(stderr, "el adaptador devolvió un diagnóstico horario inválido")
		return 1
	}

	report := map[string]any{
		"schema_version":         "1.0.0",
		"status":                 status,
		"wall_clock_observed_at": canonical.WallClockObservedAt,
		"service_state":          canonical.ServiceState,
		"synchronization_state":  canonical.SynchronizationState,
		"mechanism":              canonical.Mechanism,
		"note":                   timeStatusNote,
	}
	if !canonical.LastSyncAt.IsZero() {
		report["last_sync_at"] = canonical.LastSyncAt
	}

	if len(args) == 2 {
		return writeJSON(stdout, report)
	}

	fmt.Fprintf(stdout, "Hora observada: %s\n", canonical.WallClockObservedAt.Format(time.RFC3339Nano))
	fmt.Fprintf(stdout, "Servicio horario: %s\n", serviceStateText(canonical.ServiceState))
	fmt.Fprintf(stdout, "Sincronización informada: %s\n", synchronizationStateText(canonical.SynchronizationState))
	fmt.Fprintf(stdout, "Mecanismo: %s\n", timeMechanismText(canonical.Mechanism))
	if canonical.LastSyncAt.IsZero() {
		fmt.Fprintln(stdout, "Última sincronización: desconocida")
	} else {
		fmt.Fprintf(stdout, "Última sincronización: %s\n", canonical.LastSyncAt.Format(time.RFC3339Nano))
	}
	if status == "unavailable" {
		fmt.Fprintln(stdout, "Disponibilidad: no disponible (el estado permanece desconocido)")
	} else {
		fmt.Fprintln(stdout, "Disponibilidad: disponible")
	}
	fmt.Fprintln(stdout, timeStatusNote)
	return 0
}

func serviceStateText(state trustedtime.ServiceState) string {
	switch state {
	case trustedtime.ServiceStateActive:
		return "activo"
	case trustedtime.ServiceStateInactive:
		return "inactivo"
	default:
		return "desconocido"
	}
}

func synchronizationStateText(state trustedtime.SynchronizationState) string {
	switch state {
	case trustedtime.SynchronizationSynchronized:
		return "sincronizado"
	case trustedtime.SynchronizationNotSynchronized:
		return "no sincronizado"
	default:
		return "desconocido"
	}
}

func timeMechanismText(mechanism trustedtime.TimeMechanism) string {
	switch mechanism {
	case trustedtime.TimeMechanismLinuxKernel:
		return "kernel de Linux (adjtimex)"
	case trustedtime.TimeMechanismWindowsW32Time:
		return "Windows Time Service (W32Time)"
	case trustedtime.TimeMechanismSystemdTimedate1:
		return "systemd timedate1"
	case trustedtime.TimeMechanismMacOSTimed:
		return "daemon timed de macOS"
	case trustedtime.TimeMechanismCustom:
		return "adaptador personalizado"
	default:
		return "desconocido"
	}
}

func readContractFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, contracts.MaxDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > contracts.MaxDocumentBytes {
		return nil, fmt.Errorf("el archivo supera el límite de %d bytes", contracts.MaxDocumentBytes)
	}
	return raw, nil
}

func writeJSON(w io.Writer, value any) int {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		fmt.Fprintf(w, "no se pudo generar la salida JSON: %v\n", err)
		return 1
	}
	return 0
}

func writeUsage(w io.Writer) {
	fmt.Fprintln(w, "SOPTRAZ — Intelligent IT Operations")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Uso:")
	fmt.Fprintln(w, "  soptraz help")
	fmt.Fprintln(w, "  soptraz version [--json]")
	fmt.Fprintln(w, "  soptraz host-info [--json]")
	fmt.Fprintln(w, "  soptraz device-profile [--json]")
	fmt.Fprintln(w, "  soptraz device-errors-report [--limit 1..100] [--json]")
	fmt.Fprintln(w, "  soptraz event-log-report [--hours 1..168] [--limit 1..500] [--json]")
	fmt.Fprintln(w, "  soptraz system-report [--json] [--include-network-addresses]")
	fmt.Fprintln(w, "  soptraz process-report [--limit 1..100] [--json]")
	fmt.Fprintln(w, "  soptraz process-activity-report [--interval 1s..30s] [--limit 1..100] [--json]")
	fmt.Fprintln(w, "  soptraz system-activity-report [--interval 1s..30s] [--json]")
	fmt.Fprintln(w, "  soptraz service-report [--limit 1..500] [--json]")
	fmt.Fprintln(w, "  soptraz windows-optimization-report [--json]  (solo Windows)")
	fmt.Fprintln(w, "  soptraz windows-startup-report [--json]  (solo Windows)")
	fmt.Fprintln(w, "  soptraz windows-software-inventory [--json]  (Windows, inventario read-only de aplicaciones)")
	fmt.Fprintln(w, "  soptraz windows-installer-candidates --directory <carpeta-local-absoluta> [--json]  (Windows, hash read-only)")
	fmt.Fprintln(w, "  soptraz windows-migration-inventory [--driver-bundle <carpeta>] [--installer-directory <carpeta>] [--json]  (Windows, inventario unificado read-only)")
	fmt.Fprintln(w, "  soptraz windows-migration-capture --driver-bundle <carpeta> --destination <carpeta> --confirm [--installer-directory <carpeta>] [--select-oem-installer <archivo>] [--select-app-installer <archivo>] [--json]  (Windows, copia verificada a otro disco físico)")
	fmt.Fprintln(w, "  soptraz windows-migration-plan --bundle <carpeta> [--json]  (Windows/WinPE, verifica y planifica sin restaurar)")
	fmt.Fprintln(w, "  soptraz windows-offline-discovery [--json] [--select ID]  (Windows/WinPE, solo lectura)")
	fmt.Fprintln(w, "  soptraz windows-driver-backup --select ID --destination <carpeta-absoluta> [--destination-scope other-disk|other-partition] [--json]  (Windows/WinPE, respaldo INF)")
	fmt.Fprintln(w, "  soptraz windows-driver-restore --bundle <carpeta-absoluta> --package <ruta-INF> --confirm [--json]  (Windows instalado, PnPUtil, un paquete por vez)")
	fmt.Fprintln(w, "  soptraz windows-driver-restore-offline --select ID --bundle <carpeta-absoluta> --package <ruta-INF> --confirm [--bundle-scope other-disk|other-partition] [--json]  (Windows/WinPE, DISM offline)")
	fmt.Fprintln(w, "  soptraz windows-offline-metadata --select ID [--json]  (SOFTWARE/SYSTEM allowlisted, solo lectura)")
	fmt.Fprintln(w, "  soptraz windows-offline-evtx-probe --fixture muestra.evtx [--json]  (prueba API, sin exportar eventos)")
	fmt.Fprintln(w, "  soptraz windows-offline-evtx --select ID --channel System|Application [--json]  (consulta privada offline)")
	fmt.Fprintln(w, "  soptraz cleanup-report [--json]")
	fmt.Fprintln(w, "  soptraz security-posture-report [--profile <id> | --organization-profile perfil.json] [--json]")
	fmt.Fprintln(w, "  soptraz security-evidence-report [--hours 1..168] [--limit 1..500] [--profile workstation-standard|workstation-shared|workstation-privileged|server|high-value] [--include-processes] [--json]")
	fmt.Fprintln(w, "  soptraz battery-report [--json]")
	fmt.Fprintln(w, "  soptraz thermal-report [--json]")
	fmt.Fprintln(w, "  soptraz graphics-report [--json]")
	fmt.Fprintln(w, "  soptraz pc-check [--json]")
	fmt.Fprintln(w, "  soptraz telemetry snapshot --json")
	fmt.Fprintln(w, "  soptraz telemetry watch [--interval 10s] [--format ndjson]")
	fmt.Fprintln(w, "  soptraz storage-report --input captura-smartctl.json [--json]")
	fmt.Fprintln(w, "  soptraz scsi-vpd-report --input captura-vpd83.bin [--json]")
	fmt.Fprintln(w, "  soptraz recovery-plan --input plan-rescate.json [--json]")
	fmt.Fprintln(w, "  soptraz rescue-readiness --scenario no-power|no-post|no-display|no-boot|storage-failure [opciones]")
	fmt.Fprintln(w, "  soptraz disk-inventory --source /dev/disco --destination /ruta/destino [--json]")
	fmt.Fprintln(w, "  soptraz disk-list [--json]  (Windows, solo lectura; números temporales)")
	fmt.Fprintln(w, "  soptraz disk-partitions --select sha256:<huella> | --number N [--json]  (Windows, solo lectura)")
	fmt.Fprintln(w, "  soptraz partition-plan --select sha256:<huella> --start-lba N --size-bytes N --type windows-data|linux-filesystem [--json]  (Windows, dry-run GPT)")
	fmt.Fprintln(w, "  soptraz partition-backup --scheme mbr|gpt --select sha256:<huella> --destination <archivo-nuevo.zip> [--json]  (Windows/WinPE, solo preservación)")
	fmt.Fprintln(w, "  soptraz partition-compare --mbr-backup <mbr.zip> --gpt-backup <gpt.zip> [--json]  (comparación read-only de capturas)")
	fmt.Fprintln(w, "  soptraz ntfs-scan --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--max-entries N] [--include-deleted] [--no-streams] [--include-indexes [--active-indexes-only]] [--max-index-entries N] [--max-residual-index-bytes BYTES] [--ndjson]")
	fmt.Fprintln(w, "  soptraz ntfs-usn-scan --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--since RFC3339] [--max-bytes N] [--max-records N] [--ndjson]")
	fmt.Fprintln(w, "  soptraz ntfs-log-scan --source <imagen|dispositivo> --size BYTES [--offset BYTES] [--max-bytes N] [--max-records N] [--ndjson]")
	fmt.Fprintln(w, "  soptraz ntfs-copy --source <imagen|dispositivo> --size BYTES --record N --sequence N --destination <archivo-nuevo> --max-bytes BYTES [--offset BYTES] [--stream NOMBRE]")
	fmt.Fprintln(w, "  soptraz ntfs-scan-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> [--max-entries N] [--include-deleted] [--no-streams] [--ndjson]  (Windows/WinPE)")
	fmt.Fprintln(w, "  soptraz ntfs-copy-partition --select sha256:<huella-disco> --partition-scheme gpt|mbr --partition-number N --first-lba N --last-lba N --partition-signature-sha256 <hex> --record N --sequence N --destination <archivo-nuevo> --max-bytes BYTES [--stream NOMBRE]  (Windows/WinPE)")
	fmt.Fprintln(w, "  soptraz rescue-console [--help]  (Windows/WinPE, menú guiado para el técnico)")
	fmt.Fprintln(w, "  soptraz field-rescue-case --select sha256:<huella> [--json]  (Windows/WinPE, expediente unificado de diagnóstico)")
	fmt.Fprintln(w, "  soptraz uefi-boot-report [--json]  (Windows/WinPE UEFI, solo lectura)")
	fmt.Fprintln(w, "  soptraz dns-test --name host [--timeout 500ms..10s] [--json]")
	fmt.Fprintln(w, "  soptraz network-test --target host:puerto [--timeout 500ms..10s] [--json]")
	fmt.Fprintln(w, "  soptraz time-status [--json]")
	fmt.Fprintln(w, "  soptraz diagnostics-path")
	fmt.Fprintln(w, "  soptraz validate <manifest|action|intervention|event|checkpoint|artifact|process-profile|tool-pack|disk-inventory-report|disk-partitions-inventory|disk-enumeration|ntfs-evidence-report|organization-security-profile> <archivo.json>")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "rescue-readiness clasifica síntomas declarados y ofrece orientación; no detecta hardware, no escribe medios ni repara.")
	fmt.Fprintln(w, "windows-offline-discovery enumera volúmenes y revalida una selección por ID.")
	fmt.Fprintln(w, "windows-driver-restore verifica manifiesto y SHA-256, y solicita a PnPUtil agregar un INF exacto; Windows aplica su política de firma/ranking. No confirma que el dispositivo quede operativo ni reinicia automáticamente.")
	fmt.Fprintln(w, "windows-driver-restore-offline verifica el bundle, revalida la instalación seleccionada y solicita a DISM agregar un único INF a Windows offline. No usa /ForceUnsigned ni /Recurse; no confirma activación PnP ni primer arranque.")
	fmt.Fprintln(w, "windows-offline-metadata revalida el ID y lee nueve campos allowlisted de SOFTWARE/SYSTEM; no procesa logs de transacción, no desbloquea cifrado y no repara.")
	fmt.Fprintln(w, "windows-offline-evtx-probe comprueba EvtQueryFilePath con un EVTX benigno explícito; no analiza el Windows averiado ni exporta XML.")
	fmt.Fprintln(w, "windows-offline-evtx revalida una instalación y consulta una copia temporal privada de System.evtx o Application.evtx; no exporta XML ni modifica el disco original.")
	fmt.Fprintln(w, "ntfs-scan requiere un rango explícito; funciona con imágenes y rutas de dispositivos accesibles en Windows, Linux y macOS. --include-indexes agrega árboles $I30 activos y evidencia residual con límites de memoria. No modifica el volumen ni demuestra contenido recuperable.")
	fmt.Fprintln(w, "ntfs-copy exporta un stream identificado por registro+secuencia MFT, lo copia por bloques con SHA-256 y se niega a sobrescribir destinos existentes; no comprueba que el destino sea otro medio físico.")
	fmt.Fprintln(w, "ntfs-usn-scan consulta $UsnJrnl:$J con presupuesto de bytes/registros, cancelación, filtro temporal y join MFT por número+secuencia. No acredita la actividad anterior a la retención del diario.")
	fmt.Fprintln(w, "ntfs-log-scan inspecciona $LogFile, decodifica redo/undo como metadatos y agrupa transacciones sin reproducirlas. Los LSN no son fechas y la ventana es circular.")
	fmt.Fprintln(w, "ntfs-scan-partition toma una partición por identidad estable + firma + rango LBA, revalida el disco antes y después y solo está soportado desde el proveedor físico Windows/WinPE.")
	fmt.Fprintln(w, "ntfs-copy-partition exporta un stream MFT de la partición física revalidada, exige destino nuevo y SHA-256, y elimina el archivo parcial cuando la operación no queda validada.")
	fmt.Fprintln(w, "rescue-console es una consola guiada de texto para WinPE; vuelve a usar los contratos de identidad y los comandos existentes. No ofrece shell libre dentro del menú.")
	fmt.Fprintln(w, "No modifica el equipo en los informes de solo lectura. dns-test consulta el resolver del sistema para un nombre explícito; network-test realiza una única conexión TCP al destino indicado. recovery-plan solo comprueba un plan declarado; disk-inventory consulta topología para preservación sin abrir discos; disk-list enumera interfaces físicas Windows y muestra números temporales; disk-partitions puede seleccionar por huella estable o número explícito, vuelve a comprobar identidad/capacidad/bus antes de presentar MBR/GPT y no modifica el medio. partition-plan vuelve a leer una unidad por huella, calcula solo un nuevo hueco interior entre particiones GPT verificadas y deja bloqueados borrado/formateo/escrituras. partition-backup preserva metadatos MBR/EBR o las cinco regiones GPT según el esquema explícito; guarda el ZIP en otro disco físico verificado, comprueba el SHA-256 de lectura posterior y no restaura ni escribe el medio de origen. partition-compare valida dos ZIP previos del mismo disco y compara rangos LBA MBR↔GPT sin modificar los respaldos ni el disco. Ambos mantienen deshabilitada la ejecución de GNU ddrescue.")
}
