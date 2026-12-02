# Informe SMART de almacenamiento

**Comando:** `soptraz storage-report --input captura-smartctl.json [--format smartctl-json] [--json]` o `soptraz storage-report --input captura-nvme-health.bin --format nvme-health-log [--json]`
**Estado:** normalizador en revisión dentro del PR #133. No está en `main` y no ejecuta smartctl.  
**Alcance:** análisis offline de capturas JSON smartctl y de volcados binarios NVMe SMART/Health LID `0x02` previamente adquiridos. No abre dispositivos ni captura datos en vivo.

## Uso actual

En un equipo donde smartmontools ya esté instalado, el técnico puede generar una captura de lectura:

```sh
smartctl -j -x DISPOSITIVO > captura-smartctl.json
go run ./cmd/soptraz storage-report --input captura-smartctl.json
go run ./cmd/soptraz storage-report --input captura-smartctl.json --json
```

`DISPOSITIVO` debe ser el dispositivo elegido por el técnico según el sistema operativo, controlador y salida de `smartctl --scan`. La ruta no es universal: puede variar en SATA, NVMe, RAID, USB y bridges. El comando de SOPTRAZ solo analiza el archivo; no intenta adivinar ni abrir dispositivos.

El lector admite archivos regulares locales y limita la captura a `contracts.MaxDocumentBytes`. Rechaza symlinks y archivos especiales. La evaluación se puede repetir sin conexión y sin el dispositivo conectado.

## Uso: volcado binario NVMe SMART/Health

El parser también acepta exactamente **512 bytes** de un log NVMe SMART / Health Information (LID 02h) que haya sido adquirido previamente por otro medio:

    go run ./cmd/soptraz storage-report --input captura-nvme-health.bin --format nvme-health-log
    go run ./cmd/soptraz storage-report --input captura-nvme-health.bin --format nvme-health-log --json

Este modo es un analizador offline, no un colector: SOPTRAZ todavía no llama a Apple `SMARTReadData` ni a `IONVMeSMARTInterface.GetLogPage`, no ejecuta comandos NVMe ni obtiene la captura desde el dispositivo. El archivo debe contener el log page completo, sin cabeceras ni bytes adicionales.

Los contadores de 128 bits se serializan como cadenas decimales exactas; nunca se truncan a uint64 ni se emiten como números JSON que puedan perder precisión. Data Units Read/Written se conservan como el contador expresado en miles de unidades de 512 bytes, redondeadas hacia arriba por la especificación; SOPTRAZ no los convierte en bytes exactos. Un valor cero en esos dos campos significa “no reportado” y se representa como ausente. Las temperaturas se conservan en Kelvin y los sensores cuyo valor es cero (no implementados) se omiten. Los bytes 232–511 del log están reservados y se ignoran; no se presentan como métricas ni como extensiones de fabricante.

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

SCSI/SAS y protocolos no reconocidos quedan como no soportados; no se extrapola una salud genérica a partir de un `passed` aislado. Para ATA se exige una tabla de atributos no vacía y se muestran los atributos que el propio dispositivo marca con `when_failed`. Para NVMe se exige el campo `critical_warning`; los contadores adicionales pueden faltar según el controlador. El campo `device_health_data_available` del informe deja explícito si la captura contiene esa evidencia mínima. `SCSI`, `SAS` y protocolos sin adaptador permanecen como no soportados. SOPTRAZ no asigna umbrales universales a atributos vendor-specific. Para NVMe se conservan critical warning, temperatura, reserva, umbral de reserva, vida útil estimada, errores de medio, entradas de error, horas y apagados no seguros.

Los bits NVMe que indican fiabilidad degradada, medio en solo lectura o fallo del respaldo de memoria volátil se marcan críticos. Reserva/temperatura fuera del umbral, errores de medio o entradas de error requieren revisión. Un 100 % o más de uso estimado de resistencia genera advertencia, no una predicción de fallo inmediato.

## Reglas de seguridad y límites

El informe incluye `preservation_plan` con prioridad, motivo, acciones, condiciones del destino y operaciones a evitar. `execution_enabled` permanece siempre en `false`: el planificador no lanza ddrescue, no copia archivos y no modifica dispositivos.

- No se ejecuta smartctl, no se abre un dispositivo y no se realizan self-tests.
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
5. En macOS, validar el ABI/SDK de `IOATASMARTInterface` y `IONVMeSMARTInterface`; para NVMe, probar `GetLogPage` LID `0x02` en modo estrictamente read-only y no asumir que el resultado corresponde a un NSID específico.
6. Validar smartctl real en hardware SATA/NVMe, USB bridge y RAID, en Windows/macOS/Linux.

Hasta cerrar esas puertas, el comando analiza capturas aportadas por el técnico, pero SOPTRAZ no declara smartmontools empaquetado ni ejecutable.

El modo binario conserva contadores de 128 bits como cadenas y no infiere un estado de salud. Cero en Data Units Read/Written se representa como no informado; los sensores de temperatura con cero se omiten, mientras que la temperatura compuesta conserva el valor crudo. Los bytes 232–511 permanecen sin interpretar por estar reservados en la especificación. El log LID `0x02` no aporta una identidad física comprobada ni, en la futura interfaz `GetLogPage` descrita por el backend Darwin de referencia, un parámetro NSID explícito.

## Referencias

- [Manual smartctl 7.5 — formato JSON y código de salida](https://fossies.org/linux/privat/smartmontools-7.5.tar.gz/smartmontools-7.5/smartctl.8.in)
- [Guía upstream de instalación y lectura JSON](https://github.com/smartmontools/smartmontools/blob/main/doc/INSTALL.md)
- [Lock upstream SOPTRAZ](../../toolpacks/field-v0.1/upstream-lock.json)


## Cobertura de regresión

Las pruebas del parser cubren: NVMe saludable, ATA con umbral histórico y actual, advertencia crítica NVMe, errores de apertura separados del estado físico, bits NVMe desconocidos, ausencia de datos, SMART no habilitado/no disponible, protocolo SCSI no soportado, ausencia de la tabla ATA o del indicador NVMe, versiones JSON futuras rechazadas, serial/ruta/argv no exportados y eliminación de caracteres de control. La CLI incluye pruebas para el tamaño máximo, archivos regulares, rechazo de symlinks cuando la plataforma permite crearlos, opciones repetidas y JSON inválido.


El JSON incluye `device_health_data_available`: es `true` solo cuando existe la evidencia mínima ATA/NVMe requerida para interpretar ese protocolo. No representa un resultado saludable; el estado final también exige SMART disponible y habilitado, resultado general aprobado, salida cero y ausencia de advertencias/incompletitudes.

**Plan de preservación:** el JSON y la salida de texto incluyen un plan conservador (`preservation_plan`). Prioriza imagen con mapfile ante alertas críticas, backup lógico verificado ante advertencias históricas y estado no evaluable cuando faltan datos o el dispositivo no es accesible. No ejecuta ninguna acción. Ver [Plan de preservación](field-preservation-plan.md).

## Verificación previa de la interfaz ATA SMART en macOS

La CI nativa macOS ejecuta `scripts/dev/check-macos-smart-abi.sh` contra el SDK que trae cada runner Apple Silicon e Intel. El probe incluye el header público `IOKit/storage/ata/ATASMARTLib.h` y comprueba en compilación:

- `ATASMARTData` y `ATASMARTDataThresholds` ocupan exactamente 512 bytes.
- Las firmas declaradas por el SDK para `SMARTReadData` y `SMARTReadDataThresholds` coinciden con los tipos esperados.
- Los offsets y el tamaño de `IOATASMARTInterface` se obtienen del header instalado, no de una vtable copiada manualmente.
- Los métodos de lectura aparecen antes del método de escritura en el contrato declarado.

El probe **no abre servicios IOKit, no crea UserClients, no invoca métodos, no enumera discos y no lee hardware**. Solo compila y ejecuta una inspección de layout de los headers del SDK. Que pase no demuestra que un provider concreto ofrezca SMART ni que el UserClient permita abrirlo.

La futura captura ATA debe llamar exclusivamente a `SMARTReadData` y, si se necesita correlacionar umbrales, `SMARTReadDataThresholds`. Quedan prohibidos `SMARTEnableDisableAutosave`, `SMARTEnableDisableOperations`, `SMARTExecuteOffLineImmediate`, `SMARTWriteLogAtAddress` y cualquier self-test. No se consultará `GetATAIdentifyData` desde el módulo de telemetría: la identidad física seguirá siendo una capacidad separada.

NVMe permanece fuera de este probe ATA. La estructura `IONVMeSMARTInterface` que utiliza smartmontools se ha reconstruido desde un header histórico de referencia; antes de invocarla necesitamos confirmar su disponibilidad y ABI contra el SDK/provider de destino, sin copiar offsets ni asumir un NSID para `GetLogPage`.
