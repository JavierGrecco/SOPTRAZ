# Planificador inicial de particiones GPT (solo vista previa)

**Estado:** el primer planificador read-only está implementado en la rama de trabajo. Solo calcula una propuesta de partición de datos nueva dentro de un hueco interior GPT; no hay executor, no hay escritura y no formatea.

## Comando

En Windows/WinPE:

```sh
soptraz partition-plan --select sha256:<huella-del-disco> --start-lba 536576 --size-bytes 16777216 --type windows-data --json
```

Tipos admitidos en esta etapa:

- `windows-data`: GPT Microsoft Basic Data.
- `linux-filesystem`: GPT Linux Filesystem Data.

La herramienta vuelve a enumerar el almacenamiento, selecciona por huella SHA-256 estable y relee el disco físico. No acepta `PhysicalDriveN` como identidad seleccionada, tamaños de sector inferidos ni una captura aportada manualmente como sustituto del adaptador nativo.

## Condiciones para producir una propuesta

- Enumeración física completa; identidad estable y bus admitidos.
- Relectura de la tabla del mismo disco, con capacidad y geometría coincidentes.
- Handle de consulta compartido de solo lectura y sin mutaciones reportadas.
- GPT con copias primaria y de respaldo verificadas, arrays coincidentes y estado `valid`.
- Sector lógico de 512 o 4096 bytes.
- Inicio alineado a 1 MiB.
- Rango solicitado completamente dentro de un hueco libre **interior**, limitado por dos particiones existentes. Esta primera versión no propone espacio anterior a la primera partición ni posterior a la última: el parser aún no expone los límites usables GPT de forma independiente para ese cálculo.
- Rango y tamaño expresados en LBA inclusivo/bytes y sin desbordamientos, solapamientos ni inconsistencias.
- Cada entrada existente debe tener un número de slot GPT no nulo, dentro del límite del parser y sin duplicados; los Type GUID y Unique GUID deben ser válidos/no nulos, y los Unique GUID no pueden repetirse.

El informe muestra el layout actual, el hueco comprobado, la partición hipotética y el layout posterior ordenado. Los números de entrada GPT y el GUID único todavía no se asignan. El filesystem se informa como `not_created`.

## Integración en Field Desktop

La Toolbox de Field incorpora un panel de vista previa de nueva partición GPT debajo del inventario del disco seleccionado. El técnico indica el LBA inicial, el tamaño en MiB y el tipo de datos. Al solicitar el cálculo, Desktop vuelve a enumerar el almacenamiento mediante la huella estable y relee la tabla; reutiliza el mismo `partitionplan.Build` que la CLI, sin implementar un segundo algoritmo.

El resultado muestra el hueco que verificó el backend, el rango propuesto, el layout posterior y los findings. Si cambia la identidad física, capacidad o bus durante la revalidación, el estado queda bloqueado y se elimina también la propuesta visual; no se conserva un hueco ni una partición hipotética basada en una captura discrepante.

El panel solo permite **calcular una vista previa**. No ofrece botón de aplicar, borrar, formatear, mover, inicializar ni reparar el arranque. El estado de ejecución y escrituras permanece en `false`; tampoco demuestra exclusividad ni reserva un número de entrada GPT.

## Bloqueos deliberados

Esta entrega no permite borrar, formatear, redimensionar, mover, copiar ni inicializar discos. Tampoco propone una partición si el inventario o la geometría tienen blockers.

Se bloquea MBR, MBR extendido/EBR, GPT parcial, copias GPT discrepantes, identidad ambigua, sectores no admitidos y layouts con rangos solapados. RAID, Storage Spaces, LVM, volúmenes compuestos, cifrado, discos dinámicos y relaciones de arranque sin resolver no se consideran simples huecos libres.

Aunque una partición aparezca como ESP, MSR, WinRE, Linux o datos, las etiquetas son evidencia del tipo GPT y no demuestran por sí solas el contenido ni sus dependencias. Por eso el comando solo propone una partición nueva de datos en espacio libre verificado: no elimina ni modifica objetos existentes.

## Garantías y límites

El contrato `partition-plan` declara siempre:

- `execution_enabled=false`
- `disk_writes_enabled=false`
- `mutations_applied=false`
- `entry_slot_assigned=false`
- `filesystem_state=not_created`

El handle de lectura compartido no demuestra exclusividad: Windows u otro proceso puede cambiar el disco después de la captura. Un futuro executor deberá volver a enumerar y revalidar identidad, Disk GUID, geometría y layout inmediatamente antes de cada operación. También necesita backup de metadatos en un destino independiente, revisión de dependencias EFI/BCD/GRUB, autorización humana separada, journal y verificación posterior.

## Siguiente secuencia

1. Completar este planificador con backup/restore verificable de metadatos GPT/MBR y huella del snapshot.
2. Incorporar topología de volúmenes, cifrado y grafo de arranque antes de planificar eliminación o formato.
3. Agregar MBR solo después de interpretar EBR y cubrir todos los slots/extents.
4. Implementar operaciones sobre discos virtuales desechables y laboratorio físico antes de abrir el executor.
5. Mantener la primera ejecución real limitada a operaciones tipadas y aprobadas; nunca aceptar scripts DiskPart libres ni invocar herramientas desde la IA.

Esta etapa es una vista previa para técnico, no una autorización ni una promesa de que un disco pueda modificarse con seguridad.
