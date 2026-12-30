# Windows Offline EVTX — análisis acotado

**Estado:** primera implementación del análisis normalizado en la rama de trabajo. La CLI reutiliza la selección Windows offline, el staging de archivo privado y la API Windows Event Log EvtQueryFilePath. No está integrada todavía en main ni validada en un USB WinPE SOPTRAZ.

## Ejecución

    soptraz windows-offline-discovery
    soptraz windows-offline-discovery --select win-ID
    soptraz windows-offline-evtx --select win-ID --channel System
    soptraz windows-offline-evtx --select win-ID --channel Application --json

La selección se vuelve a enumerar antes de abrir el log. Solo se admiten los canales System y Application; Security, Setup y rutas arbitrarias no están permitidos.

## Camino de lectura

1. Se revalida el identificador de la instalación Windows y su volumen.
2. Se abre el EVTX original en lectura y sin seguir reparse points.
3. Se crea una copia temporal con ACL restringida en un Volume GUID distinto al volumen fuente.
4. Se copian bytes con límites, se comprueba identidad/metadatos antes y después, tamaño y SHA-256 de la copia y del handle final.
5. EvtQueryFilePath consulta únicamente la copia temporal, en orden inverso para priorizar eventos recientes.
6. EvtNext/EvtRender recuperan una muestra limitada; el parser portable solo conserva campos normalizados de la allowlist.
7. Los handles se cierran y el staging temporal se elimina; un fallo de limpieza degrada el resultado a partial.

La copia temporal implica escrituras en el entorno de rescate, pero el volumen de la instalación seleccionada no recibe escrituras. Un Volume GUID distinto no demuestra que ambos volúmenes estén en discos físicos distintos. No se incluye ni persiste el XML bruto.

## Límites duros

- Archivo de origen: 4 KiB a 64 MiB.
- Muestra: hasta 128 eventos recientes.
- XML por evento: 64 KiB como máximo.
- XML renderizado acumulado: 8 MiB como máximo.
- Se omiten los eventos ajenos a proveedores e IDs reconocidos.
- La cancelación se comprueba entre llamadas; una llamada nativa bloqueada no se puede cancelar desde el contexto Go.
- El informe no contiene mensajes localizados, rutas, nombres de equipo, usuarios, SIDs, líneas de comandos ni valores de EventData arbitrarios.

## Eventos normalizados

| Canal | Proveedores / IDs admitidos | Categoría |
|---|---|---|
| System | Kernel-General 12/13; EventLog 6005/6006/6008; Kernel-Power 41 | Inicio, apagado y apagado inesperado |
| System | WER-SystemErrorReporting 1001 | BugCheck; solo extrae el código hexadecimal |
| System | Service Control Manager 7000/7001/7009/7011/7023/7024/7031/7034 | Fallo, dependencia, timeout o terminación de servicio |
| System | Disk 7/11/51/153/157; storahci/stornvme/StorPort 129 | Errores, reintentos, resets o retirada de almacenamiento |
| System | Ntfs 55/98/140; Kernel-PnP 219 | Señales de filesystem o carga de driver |
| Application | Application Error 1000; Windows Error Reporting 1001; Application Hang 1002 | Cierre inesperado, informe de error o aplicación bloqueada |

Los IDs/proveedores son una allowlist conservadora, no una taxonomía completa de Windows. Se ampliará con fixtures reales versionadas y revisión de privacidad. La presencia de un evento es evidencia contextual, no prueba causalidad.

## Interpretación de estados

- available: la consulta terminó y el informe se pudo normalizar.
- analysis_status=no_events: el log no devolvió registros.
- analysis_status=no_matching_events: la muestra fue leída, pero ninguno de sus eventos coincide con la allowlist.
- analysis_status=partial: se alcanzó un límite o hubo eventos que no pudieron interpretarse.
- status=partial: la consulta, renderización, cierre o verificación no pudo completarse.

**Importante:** no_matching_events no significa que Windows esté sano. Una muestra limitada tampoco demuestra que el registro completo no contenga fallos.

## Qué no hace

No repara BCD/EFI, no cambia servicios, no revierte drivers, no ejecuta instaladores, no desbloquea BitLocker, no escribe en el volumen Windows, no inicia la PC y no sustituye un análisis de memoria o hardware. La restauración de un driver INF sigue siendo una operación separada y explícita con DISM; el arranque correcto debe verificarse después en el hardware real.

## Validación pendiente

La prueba de smoke existente cubre EvtQueryFilePath y staging privado en Windows convencional con una fixture upstream fijada por tamaño y Git blob hash. La nueva matriz debe agregar fixtures System/Application con eventos representativos y comprobar el parser/allowlist; falta ejecutar el conjunto en WinPE x64/ARM64 real, confirmar disponibilidad de wevtapi.dll, evaluar permisos, medios BitLocker y NTFS/ReFS, y revisar independientemente la política de campos exportados.
