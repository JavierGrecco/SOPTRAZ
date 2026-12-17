# Windows Offline Registry Report — contrato funcional propuesto

**Estado:** parser Go experimental implementado sobre snapshots inmutables; apertura de hives reales e integración CLI/Desktop pendientes.  
**Seguimiento:** [Issue #148 — Field Rescue](https://github.com/JavierGrecco/SOPTRAZ/issues/148).  
**Decisión relacionada:** [ADR-0030](../decisions/ADR-0030-offline-registry-inspection.md).

## Estado de implementación al 2026-12-17

Existe `ReadRegistryMetadataSnapshot` para las hives `SOFTWARE` y `SYSTEM`. Solo interpreta la allowlist definida en este documento y solo cuando la validación estructural previa devuelve `clean`. El informe incluye fecha UTC, tamaño y SHA-256 de la captura, estados por campo y banderas explícitas de no mutación/no escritura/no invocación de herramientas.

El parser navega únicamente celdas asignadas cuyos offsets coinciden con límites exactos descubiertos al recorrer la cadena de HBIN/celdas. Los tests actuales usan fixtures sintéticos; incluyen una regresión que rechaza un encabezado de celda falso incrustado en el payload de otra celda.

**No equivale a lectura de una instalación Windows real.** SOPTRAZ todavía no abre los archivos desde un volumen seleccionado, no demuestra estabilidad del archivo durante una captura desde disco, no trata reparse points/junctions, no compara aún resultados con Offreg/Windows, no tiene pruebas WinPE x64/ARM64 con hives reales y no conecta el informe al CLI ni a Toolbox Desktop. No leer ni modificar discos de clientes con este prototipo.

## Propósito

Obtener una identificación técnica mínima de una instalación Windows seleccionada explícitamente desde WinRE/WinPE. El informe permitirá distinguir una instalación localizada de una instalación cuya hive puede leerse con cobertura suficiente.

No será un editor del Registro, un lector general de claves ni una herramienta de extracción de credenciales.

## Primera etapa prevista

Solo se admitirán dos hives:

- \`SOFTWARE\`: \`Microsoft\\Windows NT\\CurrentVersion\` — ProductName, EditionID, DisplayVersion, CurrentBuild, UBR e InstallationType.
- \`SYSTEM\`: \`Select\` — Current, Default y LastKnownGood.

Los nombres y valores se normalizarán y limitarán. No se devolverán bytes crudos, secretos, perfiles, SID de usuarios, ProductId, ni claves fuera de la allowlist. Los tipos inesperados o datos no válidos quedarán visibles como estados de campo, no se convertirán a valores predeterminados.

## Secuencia obligatoria

1. Volver a enumerar volúmenes y revalidar el identificador de la instalación seleccionada.
2. Resolver únicamente \`System32\\Config\\SYSTEM\` o \`System32\\Config\\SOFTWARE\` bajo esa instalación.
3. Rechazar archivos ausentes, directorios, reparse points, rutas que escapen del volumen, tamaño fuera del límite o cambios concurrentes.
4. Capturar una copia inmutable en memoria con un presupuesto explícito y calcular SHA-256 de esa captura.
5. Comprobar estructura REGF. Una hive dirty, corrupta, truncada o desconocida no se recupera ni se consulta automáticamente.
6. Leer solo valores allowlisted mediante el parser que supere auditoría y pruebas comparativas.
7. Cerrar todos los handles, redactar la salida y registrar cobertura/limitaciones.

No se consultarán \`LOG\`, \`LOG1\` ni \`LOG2\`; no se hará replay, reparación, montaje, desbloqueo, escritura o cambio de permisos.

## Contrato de resultado

El informe deberá contener:

- \`schema_version\`, fecha UTC y estado global;
- instalación seleccionada, referencia de volumen y hive consultada;
- tamaño de la captura y SHA-256 de los bytes capturados;
- estado estructural REGF;
- valores normalizados y estado individual de cada campo: \`present\`, \`missing\`, \`invalid_type\`, \`invalid_data\`, \`unavailable\` o \`not_read\`;
- advertencias y cobertura;
- \`mutations_applied=false\`, \`disk_writes_enabled=false\` y \`tools_invoked=false\`.

Un hash confirma la identidad de la captura en memoria; no autentica la fuente ni demuestra que el archivo no haya sido manipulado antes de la lectura.

## No forma parte de la primera etapa

- SAM/SECURITY, cuentas, hashes de contraseñas, secretos, claves de recuperación o datos de perfil.
- Lectura de servicios, controladores, Run keys, tareas, políticas o software instalado.
- EVTX offline, LOG replay o lectura de archivos de transacción.
- Reparación de hive, Registro, BCD/EFI, servicios, drivers o component store.
- Escritura sobre la instalación offline o el disco original.

## Bloqueos antes de habilitar lectura de hives reales

- Captura desde archivos con límites de tamaño/tiempo, manejo de cancelación y garantías de estabilidad del origen.
- Apertura segura no-follow: rechazar symlinks/reparse points/junctions y validar que la ruta permanece bajo la instalación seleccionada.
- Fixtures reales de Windows debidamente autorizadas, hives válidas/sucias/actualizadas y comparación independiente contra Windows/Offreg.
- WinPE x64 y ARM64 reales, límites de recursos, fuzzing, pruebas de concurrencia y revisión de seguridad independiente.
- Integración en un informe exterior que relacione la instalación/volumen seleccionado con cada hive y exponga cobertura, sin filtrar rutas/secretos.
- M1.4/TUF continúa obligatorio para cualquier binario auxiliar; M1.5 sigue obligatorio para ejecución externa.
