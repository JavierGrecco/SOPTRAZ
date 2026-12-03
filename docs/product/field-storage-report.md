# Informe SMART de almacenamiento

**Comando:** `soptraz storage-report --input captura-smartctl.json [--format smartctl-json] [--json]`, `soptraz storage-report --input captura-nvme-health.bin --format nvme-health-log [--json]` o, en macOS, `soptraz storage-report --device disk0 [--json]`.
**Estado:** parser offline y colectores ATA/NVMe nativos read-only en revisión dentro del PR #133 (draft). CI #1227 y #1229 aprobaron 7/7 jobs; no está en `main`, no ejecuta smartmontools y todavía no se probó con discos físicos.
**Alcance:** analiza capturas JSON smartctl y volcados binarios NVMe LID `0x02`; en macOS puede leer ATA SMART o el bloque NVMe SMART/Health del controlador de un disco completo elegido explícitamente mediante IOKit. La captura NVMe no se atribuye a un namespace. No realiza pruebas ni escrituras de almacenamiento.

## Uso actual

En un equipo donde smartmontools ya esté instalado, el técnico puede generar una captura de lectura:

```sh
smartctl -j -x DISPOSITIVO > captura-smartctl.json
go run ./cmd/soptraz storage-report --input captura-smartctl.json
go run ./cmd/soptraz storage-report --input captura-smartctl.json --json
```

`DISPOSITIVO` debe ser el dispositivo elegido por el técnico según el sistema operativo, controlador y salida de `smartctl --scan`. La ruta no es universal: puede variar en SATA, NVMe, RAID, USB y bridges. El comando de SOPTRAZ solo analiza el archivo; no intenta adivinar ni abrir dispositivos.

El lector admite archivos regulares locales y limita la captura a `contracts.MaxDocumentBytes`. Rechaza symlinks y archivos especiales. La evaluación se puede repetir sin conexión y sin el dispositivo conectado.

## Uso: lectura ATA SMART nativa en macOS

En macOS, el técnico puede solicitar una captura del disco completo seleccionado:

    ./soptraz storage-report --device disk0
    ./soptraz storage-report --device /dev/disk0 --json

Esta primera versión acepta únicamente nombres BSD de disco completo (por ejemplo, disk0). Rechaza particiones como disk0s1 y alias rdiskN. El comando no enumera discos ni elige uno por su cuenta: el técnico debe identificar y seleccionar el dispositivo correcto. Esta sección describe la ruta ATA: requiere un provider ATA SMART compatible. La misma opción `--device` intenta primero el provider NVMe nativo, descrito en la sección siguiente; si no existe, pasa a ATA. Los bridges USB/RAID que no ofrecen passthrough quedan fuera y cada modelo debe validarse por separado.

La implementación resuelve el nombre mediante IOBSDNameMatching, recorre la cadena de servicios IOKit y solicita la interfaz pública IOATASMARTInterface al provider ATA. Solo invoca:

- SMARTReadData: lectura de la estructura ATA SMART de 512 bytes.
- SMARTReadDataThresholds: lectura opcional de los umbrales de 512 bytes.

No consulta GetATAIdentifyData, SMARTReturnStatus ni ejecuta SMARTValidateReadData. Tampoco habilita/deshabilita SMART, cambia autosave, inicia operaciones offline, lee/escribe logs ni ejecuta self-tests. No hay fallback automático a smartctl, diskutil ni comandos de shell.

El parser verifica tamaño, checksum, revisión, consistencia entre estructuras y ausencia de IDs duplicados. Solo conserva ID de atributo, flags y valores normalizados; no exporta nombre BSD, serie, modelo, firmware ni bytes crudos. Distingue el atributo ATA de pre-fallo (bit 0 de flags) de los atributos advisory: alcanzar el umbral actual en un atributo de pre-fallo genera un hallazgo crítico; alcanzarlo en uno advisory, un aviso. Si el peor valor histórico alcanzó el umbral y el actual está recuperado, se informa por separado como aviso histórico. Si los umbrales no están disponibles, no presume que los atributos estén dentro de límites. No llama al método de estado global SMARTReturnStatus: por eso un informe sin umbrales superados permanece como desconocido y nunca recibe healthy por esta captura aislada. Los umbrales de fabricante no se convierten en predicciones universales de vida útil.

La llamada IOKit es síncrona: el contexto se comprueba antes de entrar al driver, pero no puede interrumpir una llamada nativa que ya está en curso. Si no existe provider compatible, la interfaz no está disponible o macOS deniega el acceso, el comando informa el error; no prueba otra ruta por detrás.

La CI compila y valida los ABI ATA y NVMe contra los headers públicos del SDK de macOS en runners Apple Silicon e Intel, y ejecuta tests con estructuras sintéticas. Esto valida declaraciones, offsets y firmas en tiempo de compilación; no prueba lectura SMART en un disco físico real ni compatibilidad con cada controlador, adaptador USB o RAID. Para habilitarlo en uso cotidiano todavía hacen falta ensayos con hardware ATA/NVMe representativo y documentar qué modelos/controladores exponen los providers.


## Uso: lectura NVMe nativa del controlador en macOS

El comando --device intenta primero la interfaz NVMe SMART de IOKit y, solo cuando el disco no expone esa capacidad, prueba el provider ATA:

    ./soptraz storage-report --device disk0
    ./soptraz storage-report --device /dev/disk0 --json

La ruta NVMe busca la propiedad NVMe SMART Capable, crea el user client NVMe y solicita `IONVMeSMARTInterface` usando los tipos, la propiedad y los UUID definidos por `NVMeSMARTLibExternal.h` en el SDK de Apple. La única operación de datos invocada es `SMARTReadData`, que entrega el bloque SMART/Health de 512 bytes. La función no llama a `GetIdentifyData` ni a `GetLogPage`, no solicita NSID, no enumera namespaces y no consulta serial, modelo, EUI o NGUID. La estructura `NVMeSMARTData` de Apple reserva expresamente los bytes 192–511; SOPTRAZ solo interpreta los campos definidos entre 0 y 191. Esto evita confundir el layout de esa interfaz antigua con el layout ampliado de un log NVMe moderno.

**Alcance:** el log SMART/Health recuperado es telemetría del controlador NVMe. SOPTRAZ lo publica como device.type=controller, device.protocol=NVMe y conserva sus contadores de 128 bits como cadenas decimales exactas en nvme_controller_smart_data. La definición de Apple solo declara campos hasta el byte 191; los 320 bytes restantes están reservados y se ignoran, sin reinterpretarlos como sensores o métricas térmicas de revisiones posteriores. No debe interpretarse como un diagnóstico individual de cada namespace ni como prueba de identidad del medio físico. Si no hay bits de alerta, el estado se conserva como desconocido; no se fabrica un resultado SMART aprobado.

La selección del dispositivo sigue siendo explícita y se limita a diskN completo. Si existe un provider NVMe, pero el acceso está denegado o la interfaz falla, el comando no lo oculta intentando un fallback ATA. El fallback ATA solo ocurre cuando no se encuentra provider NVMe compatible. Esta interfaz depende de que el provider macOS exponga la propiedad y user client; su presencia no está garantizada en todos los modelos, bridges o versiones de macOS.

La CI compila el CGo y ejecuta los tests en macOS Intel y Apple Silicon, mientras que el probe de ABI compara las declaraciones ATA y NVMe con los headers del SDK instalado. Eso no equivale a lectura con SSD físico real. En particular, todavía debe verificarse en el MacBook Air y en modelos de controlador representativos. No se afirma aún compatibilidad del SSD interno.

## Uso: volcado binario NVMe SMART/Health

El parser también acepta exactamente **512 bytes** de un log NVMe SMART / Health Information (LID 02h) que haya sido adquirido previamente por otro medio:

    go run ./cmd/soptraz storage-report --input captura-nvme-health.bin --format nvme-health-log
    go run ./cmd/soptraz storage-report --input captura-nvme-health.bin --format nvme-health-log --json

Este modo es un analizador offline, no un colector: SOPTRAZ todavía no llama a Apple `SMARTReadData` ni a `IONVMeSMARTInterface.GetLogPage`, no ejecuta comandos NVMe ni obtiene la captura desde el dispositivo. El archivo debe contener el log page completo, sin cabeceras ni bytes adicionales.

Los contadores de 128 bits se serializan como cadenas decimales exactas; nunca se truncan a uint64 ni se emiten como números JSON que puedan perder precisión. Data Units Read/Written se conservan como el contador expresado en miles de unidades de 512 bytes, redondeadas hacia arriba por la especificación; SOPTRAZ no los convierte en bytes exactos. Un valor cero en esos dos campos significa “no reportado” y se representa como ausente. Las temperaturas conservan el valor original en Kelvin y exponen también una conversión entera a °C (`K − 273`) para facilitar la lectura técnica, siguiendo la misma convención de presentación de smartmontools. Una temperatura compuesta igual a cero se considera no informada; los sensores cuyo valor es cero (no implementados) se omiten. Los bytes 232–511 del log están reservados y se ignoran; no se presentan como métricas ni como extensiones de fabricante.

El informe muestra bytes de advertencias sin aplicar todavía un veredicto de salud. No asume que un volcado aislado baste para decidir integridad, vida útil o aptitud de rescate. No incorpora identidad de controlador, namespace, número de serie, WWN, NGUID ni EUI.

## Interpretación

smartctl usa un código de salida en forma de máscara de bits. Por eso, un valor distinto de cero no significa automáticamente que el disco esté físicamente dañado:

| Bit | Significado normalizado | Tratamiento SOPTRAZ |
|---|---|---|
| 0 | Error al interpretar argumentos o error interno | Evaluación no concluyente |
| 1 | No se pudo abrir/identificar el dispositivo o se omitió por estado de energía | No accesible; no se declara daño |
| 2 | Falló un comando SMART/ATA o checksum | Datos incompletos; revisar controlador, permisos o enlace |
| 3 | Estado SMART informa DISK FAILING | Crítico |
| 4 | Atributo pre-failure alcanzó el umbral actual | Crítico |
| 5 | Atributo superó un umbral en el pasado | Atención, no fallo actual automático |
| 6 | Existen entradas en el registro de errores | Atención e inspección |
| 7 | Existen errores en el registro de autopruebas | Atención e inspección |

SCSI/SAS y protocolos no reconocidos quedan como no soportados; no se extrapola una salud genérica a partir de un `passed` aislado. Para ATA se exige una tabla de atributos no vacía y se muestran los atributos que el propio dispositivo marca con `when_failed`. Para capturas NVMe de `smartctl` y el log estándar LID `0x02` se interpreta `critical_warning` y, cuando están presentes, temperatura, reserva, vida útil estimada y contadores. La captura nativa de Apple tiene un conjunto de campos más acotado: no se infieren sensores ni datos que su estructura no expone. El campo `device_health_data_available` deja explícita la evidencia mínima disponible. `SCSI`, `SAS` y protocolos sin adaptador permanecen como no soportados. SOPTRAZ no asigna umbrales universales a atributos vendor-specific.

Los bits NVMe que indican fiabilidad degradada, medio en solo lectura o fallo del respaldo de memoria volátil se marcan críticos. Reserva/temperatura fuera del umbral, errores de medio o entradas de error requieren revisión. Un 100 % o más de uso estimado de resistencia genera advertencia, no una predicción de fallo inmediato.

## Reglas de seguridad y límites

El informe incluye `preservation_plan` con prioridad, motivo, acciones, condiciones del destino y operaciones a evitar. `execution_enabled` permanece siempre en `false`: el planificador no lanza ddrescue, no copia archivos y no modifica dispositivos.

- El modo de archivo no ejecuta smartctl ni abre dispositivos. El modo nativo macOS abre exclusivamente la interfaz IOKit del disco completo seleccionado: en NVMe invoca solo `IONVMeSMARTInterface.SMARTReadData`; si no hay provider NVMe, usa ATA con `SMARTReadData` y, cuando está disponible, `SMARTReadDataThresholds`. No consulta identidad ni ejecuta self-tests.
- No se ejecutan CHKDSK, fsck, benchmarks, escaneos de superficie, desfragmentación ni reparaciones.
- El JSON normalizado omite número de serie, WWN, argumentos originales y la ruta/identificador original del dispositivo. La captura fuente puede contener esos valores: tratarla como sensible y no compartirla sin revisarla.
- Un estado `healthy` exige que SMART esté disponible y habilitado, que el resultado general pase y que el código de salida sea cero sin señales incompletas. Solo significa que los campos presentes no reportaron alertas; no garantiza que el disco esté sano ni que no haya fallos intermitentes.
- Si la consulta no puede acceder al dispositivo, si SMART no está disponible o si faltan campos, el estado queda como no accesible, no soportado o desconocido. No se interpreta como aprobado.
- Los contadores, umbrales y mensajes pertenecen al firmware/controlador; bridges USB, RAID, drivers o permisos pueden ocultar datos o limitar el passthrough.
- Si hay desconexiones, errores de lectura, ruidos anormales o alertas críticas, evitar escrituras y pruebas largas. Priorizar decisión de preservación/imagen hacia un destino separado antes de reparar el filesystem.

## Qué falta para automatizarlo en SOPTRAZ

El parser es un paso de integración, no la incorporación completa del proyecto upstream. Para que el técnico use SMART desde la interfaz SOPTRAZ sin ejecutar herramientas manualmente faltan:

1. Verificar OpenPGP de los bytes reales de smartmontools 7.5 con fingerprint fijado.
2. Crear los builds por OS/arquitectura, fuente GPL correspondiente, avisos, parches reproducibles y SBOM.
3. Publicar un Tool Pack offline verificable y resolver el estado de confianza last-known-good después de reiniciar sin Internet.
4. Completar el runner de mínimo privilegio con rutas privadas, perfiles tipados, cuotas, timeout, cancelación y auditoría.
5. En macOS existen rutas nativas ATA y NVMe read-only. La implementación NVMe usa directamente `NVMeSMARTData`, `IONVMeSMARTInterface` y los UUID del header `IOKit/storage/nvme/NVMeSMARTLibExternal.h` del SDK; ya no mantiene una copia local del prefijo de la vtable. El probe verifica la firma de `SMARTReadData`, offsets del bloque de 512 bytes y posiciones de los métodos de la interfaz contra ese header. Falta ensayar ambas rutas con discos físicos y controladores reales; NVMe se mantiene a nivel de controlador, sin `NSID` ni `GetLogPage`.
6. Validar smartctl real en hardware SATA/NVMe, USB bridge y RAID, en Windows/macOS/Linux.

Hasta cerrar esas puertas, `--input` sigue siendo un analizador de capturas aportadas por el técnico y `--device` ofrece colectores nativos read-only únicamente en macOS, todavía en el PR #133 y pendientes de prueba física. SOPTRAZ no declara smartmontools empaquetado ni ejecutable.

El modo offline del log NVMe estándar LID `0x02` conserva contadores de 128 bits como cadenas; cero en Data Units Read/Written significa no informado; los sensores cero se omiten y los bytes 232–511, reservados por ese formato, no se interpretan. La captura nativa Apple es distinta: `SMARTReadData` devuelve la estructura `NVMeSMARTData` de Apple, que solo define campos hasta el byte 191 y reserva 192–511. Su telemetría no incluye NSID ni prueba identidad física.

## Referencias

- [Apple — ATASMARTLib.h](https://developer.apple.com/documentation/iokit/atasmartlib_h)
- [Apple — IOATASMARTInterface](https://developer.apple.com/documentation/iokit/ioatasmartinterface)
- [Apple — NVMeSMARTData](https://developer.apple.com/documentation/iokit/nvmesmartdata)
- [Apple — IOBSDNameMatching](https://developer.apple.com/documentation/iokit/1514486-iobsdnamematching)

- [Manual smartctl 7.5 — formato JSON y código de salida](https://fossies.org/linux/privat/smartmontools-7.5.tar.gz/smartmontools-7.5/smartctl.8.in)
- [Guía upstream de instalación y lectura JSON](https://github.com/smartmontools/smartmontools/blob/main/doc/INSTALL.md)
- [Lock upstream SOPTRAZ](../../toolpacks/field-v0.1/upstream-lock.json)


## Cobertura de regresión

Las pruebas del parser cubren: NVMe saludable, ATA con umbral histórico y actual, advertencia crítica NVMe, errores de apertura separados del estado físico, bits NVMe desconocidos, ausencia de datos, SMART no habilitado/no disponible, protocolo SCSI no soportado, ausencia de la tabla ATA o del indicador NVMe, versiones JSON futuras rechazadas, serial/ruta/argv no exportados y eliminación de caracteres de control. La CLI incluye pruebas para el tamaño máximo, archivos regulares, rechazo de symlinks cuando la plataforma permite crearlos, opciones repetidas y JSON inválido.


El JSON incluye `device_health_data_available`: es `true` solo cuando existe la evidencia mínima ATA/NVMe requerida para interpretar ese protocolo. No representa un resultado saludable; el estado final también exige SMART disponible y habilitado, resultado general aprobado, salida cero y ausencia de advertencias/incompletitudes.

**Plan de preservación:** el JSON y la salida de texto incluyen un plan conservador (`preservation_plan`). Prioriza imagen con mapfile ante alertas críticas, backup lógico verificado ante advertencias históricas y estado no evaluable cuando faltan datos o el dispositivo no es accesible. No ejecuta ninguna acción. Ver [Plan de preservación](field-preservation-plan.md).

## Verificación previa de las interfaces ATA y NVMe SMART en macOS

La CI nativa macOS ejecuta `scripts/dev/check-macos-smart-abi.sh` contra el SDK que trae cada runner Apple Silicon e Intel. El probe incluye los headers públicos `IOKit/storage/ata/ATASMARTLib.h` y `IOKit/storage/nvme/NVMeSMARTLibExternal.h` y comprueba en compilación:

- `ATASMARTData` y `ATASMARTDataThresholds` ocupan exactamente 512 bytes.
- Las firmas declaradas por el SDK para `SMARTReadData` y `SMARTReadDataThresholds` coinciden con los tipos esperados.
- Los offsets y el tamaño de `IOATASMARTInterface` se obtienen del header instalado, no de una vtable copiada manualmente.
- Los métodos ATA de lectura aparecen antes del método de escritura en el contrato declarado.
- `NVMeSMARTData` ocupa exactamente 512 bytes y mantiene los offsets documentados de sus campos (incluidos los 320 bytes reservados desde el byte 192).
- La firma SDK de `IONVMeSMARTInterface.SMARTReadData` coincide con `(void *, NVMeSMARTData *)`; también se comprueban los offsets de `version`, `revision`, `SMARTReadData`, `GetIdentifyData` y `GetLogPage`.

El probe **no abre servicios IOKit, no crea UserClients, no invoca métodos, no enumera discos y no lee hardware**. Solo compila y ejecuta una inspección de layout de los headers del SDK. Que pase no demuestra que un provider concreto ofrezca SMART ni que el UserClient permita abrirlo.

La captura ATA llama exclusivamente a `SMARTReadData` y, si se necesita correlacionar umbrales, `SMARTReadDataThresholds`. Quedan prohibidos `SMARTEnableDisableAutosave`, `SMARTEnableDisableOperations`, `SMARTExecuteOffLineImmediate`, `SMARTWriteLogAtAddress` y cualquier self-test. No se consultará `GetATAIdentifyData` desde el módulo de telemetría: la identidad física seguirá siendo una capacidad separada.

La ruta NVMe también consume los tipos y UUID del SDK de Apple, y el probe verifica el ABI contra `NVMeSMARTLibExternal.h` (incluido el método `SMARTReadData` en el offset 40 de 64 bits). Esto no reemplaza una validación con un provider NVMe físico ni atribuye el resultado a un namespace. `GetIdentifyData` y `GetLogPage` no se invocan.

Para analizar una captura SCSI VPD page 0x83 de forma offline existe un comando separado: [Informe SCSI VPD 0x83](field-scsi-vpd-report.md). No ejecuta INQUIRY ni establece identidad física.
