# Informe correlacionado de evidencia NTFS

**Estado:** primera implementación compartida en el PR #142; no integrada en `main`. La función genera el contrato `ntfs-evidence-report`, versión `1.0.0`, desde el módulo común `internal/modules/ntfsread`.

## Qué reúne

El constructor toma muestras ya recolectadas de cuatro fuentes:

- **MFT:** identidad número+secuencia, rutas actuales, estado activo/inactivo y marcas de `$STANDARD_INFORMATION` y cada `$FILE_NAME`, mantenidas como orígenes separados.
- **$I30:** nombres observados en índices activos o residuales, con identidad de directorio y destino, namespace y estado de coincidencia MFT.
- **USN:** eventos retenidos del diario de cambios. V2/V3 pueden aportar timestamp; V4 se conserva sin hora cuando el formato no lo proporciona.
- **$LogFile:** operaciones, referencias de atributo, transacciones agrupadas y LSN. Las transacciones conservan estado committed/forgotten y si quedaron abiertas en el borde de la ventana; el LSN conserva su representación decimal exacta como etiqueta de orden y nunca se convierte en fecha.

Las filas relacionables usan el par MFT número+secuencia, que evita unir registros de archivos distintos cuando un slot fue reutilizado. La identidad compartida demuestra relación técnica entre referencias observadas, no una acción de usuario ni que dos filas representen el mismo acto.

## CLI

El comando abre únicamente el rango que el técnico indica, con handle de lectura y lector NTFS delimitado:

```bash
soptraz ntfs-evidence-report --source <imagen-o-dispositivo> --size BYTES --json
```

Opciones de adquisición y presupuesto:

- `--offset`: desplazamiento dentro de la imagen o dispositivo; por defecto cero.
- `--max-entries`, `--max-index-entries`: límites para MFT y evidencia $I30.
- `--max-usn-bytes`, `--max-usn-records`: presupuesto del diario USN.
- `--max-log-bytes`, `--max-log-records`: presupuesto de $LogFile.
- `--include-deleted`: conserva candidatos MFT inactivos como metadatos únicamente.
- `--active-indexes-only`: omite la pasada de nombres residuales/slack de $I30.
- `--strict`: solicita el modo de validación estructural estricta del parser.
- `--json`: escribe un único documento JSON versionado.

La salida indica el estado por fuente, cantidad observada y representada, truncamiento, advertencias, transacciones agrupadas y alcance. Una fuente no consultada se marca `not_collected`; si falta una de las cuatro familias, el informe agregado queda `partial`. Los límites de filas se declaran en `rows_omitted`.

## Field Desktop

La Toolbox entrega al mismo constructor Go las muestras ya obtenidas por el inventario NTFS, los paneles USN y $LogFile. El constructor no vuelve a abrir el disco ni dispara lecturas: normaliza y correlaciona la evidencia presente en memoria. La interfaz representa el mismo modelo de filas que la CLI y permite exportar el informe completo como JSON.

La ruta de inventario físico, los paneles de USN y $LogFile y su revalidación de disco siguen siendo inicialmente Windows/WinPE. La CLI común puede procesar imágenes o rangos NTFS accesibles en Windows, Linux y macOS; los proveedores físicos equivalentes de Linux/macOS no forman parte de esta entrega.

## Interpretación y límites

- Un timestamp solo se publica cuando la fuente lo aporta y es interpretable.
- Las marcas de `$STANDARD_INFORMATION` describen metadatos del registro MFT; las de `$FILE_NAME` pertenecen a cada nombre/enlace. Las diferencias pueden ser normales y no prueban timestomping ni actividad humana.
- Los registros USN V4 que carecen de timestamp siguen visibles, sin hora inventada.
- LSN identifica orden dentro del diario transaccional; no es un reloj.
- Los nombres $I30 son observaciones de un índice activo o residual, no fechas de actividad ni prueba de contenido recuperable.
- `CurrentPath` y las rutas MFT son resoluciones del estado actual; no se presentan como rutas históricas del evento.
- Los diarios pueden rotar, contener huecos sparse, estar vacíos, dañados o no disponibles. El informe conserva las brechas y los estados de cada fuente.
- El parser puede confirmar su propio modo de solo lectura; el informe mantiene `physical_read_only_proven=false` y `mutations_applied=false`. No prueba exclusividad del handle ni impide escrituras concurrentes de otros procesos.

Esta entrega no monta volúmenes, repara NTFS, reproduce redo/undo, habilita descifrado, recupera contenido sobreescrito ni modifica particiones. El informe es evidencia diagnóstica y no autoriza por sí solo una intervención.

## Validación requerida

Las pruebas sintéticas verifican correlación por número+secuencia, marcas temporales MFT separadas, ausencia de timestamp artificial para USN V4/LSN, rutas actuales, estados por fuente y comportamiento parcial ante límites. CI multiplataforma y Desktop CI comprueban compilación y tipos; no sustituyen imágenes Windows reales, WinPE ni ensayos con discos físicos. La integración permanece en Draft hasta completar los gates del PR y la revisión independiente.
