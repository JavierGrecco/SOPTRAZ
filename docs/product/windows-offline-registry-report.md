# Windows Offline Registry Report — contrato funcional

**Estado:** prototipo funcional experimental en la rama activa: adquisición nativa Windows, parser allowlisted, CLI y Toolbox Desktop. No está aprobado para producción ni integrado en main.  
**Seguimiento:** [Issue #148 — Field Rescue](https://github.com/JavierGrecco/SOPTRAZ/issues/148).  
**Decisión relacionada:** [ADR-0030](../decisions/ADR-0030-offline-registry-inspection.md).

## Estado de implementación al 2026-12-18

Existe `ReadRegistryMetadataSnapshot` para las hives `SOFTWARE` y `SYSTEM`. Solo interpreta la allowlist definida en este documento y solo cuando la validación estructural previa devuelve `clean`. Cada informe de hive incluye tamaño y SHA-256 de la captura, estados por campo y banderas explícitas de no mutación/no escritura/no invocación de herramientas.

El parser navega únicamente celdas asignadas cuyos offsets coinciden con límites exactos descubiertos al recorrer la cadena HBIN/celdas. Los tests sintéticos incluyen regresiones frente a índices malformados, límites de celda falsos y datos UTF-16 inválidos.

La adquisición nativa Windows abre la raíz del volumen GUID y avanza por `Windows → System32 → Config → SOFTWARE/SYSTEM` con `NtCreateFile`, `RootDirectory` y `OBJ_DONT_REPARSE`; verifica atributos y tipo desde cada handle y falla cerradamente si no puede mantener esa garantía. La hive se abre con un modo de compartición que impide escrituras/borrados concurrentes, se captura en bloques cancelables de 1 MiB y se comparan volumen, File ID, tamaño y marcas de tiempo antes y después. El límite es 256 MiB por hive. No hay fallback basado en concatenar rutas.

`ReadSelectedRegistryMetadataBundle` revalida el ID de instalación, lee ambas hives de forma independiente y mantiene estado separado: si una está dirty, corrupta, ausente o inaccesible, no oculta el resultado válido de la otra. Se integró en CLI (`windows-offline-metadata --select ID [--json]`) y en Toolbox Desktop mediante una acción explícita posterior al descubrimiento y selección.

La cabeza `4aecb1a` aprobó CI #1735 **7/7** y Desktop #406 **4/4** en Windows, Ubuntu, macOS ARM e Intel. Esto valida compilación y pruebas automatizadas, pero **no equivale a validación de producción**: faltan hives reales autorizadas, comparación independiente con Windows/Offreg y ensayos WinRE/WinPE x64/ARM64 en laboratorio. No utilizar todavía en discos de clientes.

## Propósito

Obtener una identificación técnica mínima de una instalación Windows seleccionada explícitamente desde WinRE/WinPE. El informe permitirá distinguir una instalación localizada de una instalación cuya hive puede leerse con cobertura suficiente.

No será un editor del Registro, un lector general de claves ni una herramienta de extracción de credenciales.

## Primera etapa prevista

Solo se admitirán dos hives:

- \`SOFTWARE\`: \`Microsoft\\Windows NT\\CurrentVersion\` — ProductName, EditionID, DisplayVersion, CurrentBuild, UBR e InstallationType.
- \`SYSTEM\`: \`Select\` — Current, Default y LastKnownGood.

Los nombres y valores se normalizarán y limitarán. No se devolverán bytes crudos, secretos, perfiles, SID de usuarios, ProductId, ni claves fuera de la allowlist. Los tipos inesperados o datos no válidos quedarán visibles como estados de campo, no se convertirán a valores predeterminados.

## Secuencia obligatoria

1. Volver a enumerar volúmenes y revalidar el identificador de la instalación seleccionada antes de adquirir el bundle.
2. Abrir la raíz del Volume GUID; abrir cada componente como nombre único relativo al handle padre con `NtCreateFile`, `RootDirectory` y `OBJ_DONT_REPARSE`.
3. Comprobar atributos y tipo desde cada handle; rechazar reparse points, directorios inesperados, dispositivos, componentes no válidos y cualquier sistema que no admita el no-follow. No degradar a rutas concatenadas.
4. Abrir la hive con permisos de lectura y sin compartir escritura/borrado; aplicar el límite de 256 MiB, copiar en bloques cancelables de 1 MiB y comparar volumen, File ID, tamaño y marcas de tiempo antes/después. Calcular SHA-256 de la copia inmutable.
5. Comprobar estructura REGF. Una hive dirty, corrupta, truncada o desconocida no se recupera ni se consulta automáticamente.
6. Leer solo valores allowlisted mediante el parser experimental.
7. Borrar explícitamente el buffer privado de la hive y su digest con `RegistryHiveSnapshot.Close()` inmediatamente después de construir el informe normalizado.
8. Cerrar todos los handles, redactar la salida y registrar cobertura/limitaciones.

El borrado limpia la copia que posee SOPTRAZ y evita conservarla deliberadamente hasta la siguiente recolección del GC. No se presenta como borrado forense de toda la memoria: el runtime puede haber creado otras copias internas.

No se consultarán `LOG`, `LOG1` ni `LOG2`; no se hará replay, reparación, montaje, desbloqueo, escritura o cambio de permisos.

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

## Bloqueos antes de habilitar uso con discos de clientes

- Fixtures reales autorizadas de Windows 10/11 y Server: hives limpias, dirty, actualizadas y dañadas; comparación independiente contra Windows/Offreg.
- Ensayos de laboratorio WinRE/WinPE x64 y ARM64: validar Volume GUID, ACL, NTFS/ReFS, versiones que admiten el no-follow y el caso de BitLocker ya desbloqueado por el operador.
- Revisar el comportamiento con ACL y archivos compartidos/concurrentes; completar pruebas adversariales y revisión independiente de seguridad.
- Probar compatibilidad y límites de recursos del medio de rescate. El Wails Desktop no se presume ejecutable dentro de WinPE.
- EVTX offline, SrtTrail, CBS/DISM, SetupAPI, Panther y BCD quedan como etapas separadas; no forman parte de esta primera allowlist.
- M1.4/TUF continúa obligatorio para cualquier binario auxiliar; M1.5 sigue obligatorio para ejecución externa.
