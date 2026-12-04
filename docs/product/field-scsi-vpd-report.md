# Informe offline de SCSI VPD 0x83

**Comando:** `soptraz scsi-vpd-report --input captura-vpd83.bin [--json]`  
**Estado:** parser offline de solo lectura integrado en `main` por PR #133. Analiza una captura proporcionada; no consulta dispositivos SCSI ni requiere acceso privilegiado.

## Uso

Primero, el técnico obtiene por un medio ya aprobado una captura binaria de la página Device Identification (0x83). Por ejemplo, `sg_vpd --page=0x83 --raw /dev/DEVICE > captura-vpd83.bin` en un entorno de laboratorio compatible. SOPTRAZ analiza el archivo local:

```sh
soptraz scsi-vpd-report --input captura-vpd83.bin
soptraz scsi-vpd-report --input captura-vpd83.bin --json
```

El comando acepta solamente una respuesta binaria completa de la página 0x83. Comprueba el código y la longitud declarada, recorre cada descriptor dentro de sus límites y rechaza páginas truncadas, longitudes incoherentes, asociaciones reservadas, bits reservados y code sets reservados. No intenta reparar ni adivinar capturas parciales.

## Qué conserva

Para cada descriptor informa:
- Asociación: `logical_unit`, `target_port` o `target_device`.
- Si el Protocol Identifier es válido (PIV) y, cuando aplica, su valor.
- Code set, tipo de designator y longitud en bytes.
- Recuentos separados por asociación.

El valor del designator no se imprime ni se serializa. Puede contener un NAA/EUI, nombre SCSI, identificador de LUN/RAID u otro dato correlacionable. El parser no calcula `stable_id` y no promueve ninguno de estos campos a `PhysicalMedia`.

## Interpretación y límites

- Un descriptor asociado a `logical_unit` identifica el LUN atendido, no necesariamente el disco físico que lo respalda. Un controlador RAID puede generar un identificador para un volumen virtual.
- `target_port` identifica un puerto de destino; `target_device` identifica el dispositivo destino según el ámbito SCSI. No deben mezclarse sus asociaciones.
- El tipo NAA o EUI-64 y el code set describen el formato del designator, no prueban que sea una unidad física independiente.
- La herramienta solo analiza bytes guardados. No ejecuta INQUIRY, no abre dispositivos, no solicita acceso exclusivo, no detiene/quiesce drivers y no modifica montajes.
- `physical_identity_verified=false`, `device_opened=false`, `tool_invoked=false` y `mutations_applied=false` son permanentes en esta salida.

La distinción entre asociación de unidad lógica, puerto y dispositivo está definida por SCSI SPC (VPD page 0x83); la herramienta upstream `sg_vpd` también permite analizar volcados binarios offline con `--inhex`/ `--raw`. Referencias: [T10 SPC, tabla de association y designator type](https://citeseerx.ist.psu.edu/document?doi=8ccc58fec92e449d22a896b92aae707d4704d09e&repid=rep1&type=pdf#page=5) y [sg_vpd manual](https://man.archlinux.org/man/sg_vpd.8.en).

## Próximas puertas

Antes de cualquier uso nativo hay que demostrar una API SCSI/SAS que no adquiera acceso exclusivo ni desactive/quiesce drivers del LUN. Si el transporte es un RAID, SAN, bridge o virtualizador, SOPTRAZ debe resolver sus miembros subyacentes mediante una interfaz independiente; el VPD 0x83 por sí solo nunca certifica independencia física.
