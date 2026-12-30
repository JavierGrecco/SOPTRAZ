# SOPTRAZ Field Reinstall & Migration

**Propósito:** conservar lo que realmente puede reinstalarse y guiar una migración de Windows sin prometer que una lista de drivers equivale a una copia completa del equipo.

**Estado a 2026-12-30:** la rama incluye captura transaccional de un bundle de migración en otro disco físico (INF verificados, instaladores elegidos y archivos de usuario seleccionados individualmente), un verificador estricto de manifiesto/árbol/hash y el comando `windows-migration-plan`, que vuelve a verificar todos los archivos y clasifica cada artefacto con sus bloqueos y siguiente paso. El plan es read-only: no ejecuta software ni restaura datos. La captura continúa `inventory_only`; la ruta offline de restauración solo inyecta un INF exacto mediante DISM con aprobación explícita. La consola WinPE ya ofrece el plan de migración, la restauración de un INF y la opción 7 para capturar archivos elegidos a otro disco físico; todavía no restaura esos archivos al Windows nuevo. El generador ISO local ADK aún no se ha ejecutado ni la imagen fue probada en VM o hardware. Siguen pendientes compatibilidad por Hardware IDs/arquitectura/build, firma CAT/AuthentiCode independiente, instaladores oficiales/dependencias/licencias, restauración de los archivos seleccionados, perfiles, ACL/ADS/metadatos y una restauración transaccional completa.
## 1. Qué significa realmente respaldar drivers

Windows separa los paquetes de controladores del instalador que el fabricante pudo haber usado para distribuirlos.

### 1.1 Paquetes INF del Driver Store

Un paquete de controlador basado en INF contiene el archivo INF, su catálogo CAT y los binarios/dependencias que forman el paquete. DISM puede exportar los paquetes de terceros de una imagen Windows y solo admite el modelo INF; no exporta instaladores EXE/MSI. Los paquetes exportados se pueden agregar a otra imagen offline mediante DISM. [Microsoft: DISM Driver Servicing](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/dism-driver-servicing-command-line-options-s14).

En Windows ya iniciado, PnPUtil puede agregar paquetes al Driver Store y aplicarlos a dispositivos coincidentes con `/add-driver <INF> /install`. Windows compara el ranking del paquete: PnPUtil no fuerza un controlador que tenga peor ranking que el que ya corresponde al dispositivo. Por lo tanto, «agregar al Driver Store» no significa «forzar cualquier versión sobre cualquier dispositivo». [Microsoft: PnPUtil command syntax](https://learn.microsoft.com/en-us/windows-hardware/drivers/devtest/pnputil-command-syntax).

**Qué conserva la primera entrega:** los archivos que DISM exportó desde los paquetes INF de terceros de la instalación offline, con inventario por ruta, tamaño y SHA-256; además interpreta algunos metadatos de la sección [Version] del INF.

**Qué no asegura todavía:** SOPTRAZ no hace una verificación Authenticode independiente antes de ejecutar PnPUtil, no certifica la compatibilidad de hardware destino ni la arquitectura/build mediante un análisis propio del INF, y no confirma que el dispositivo quede operativo. La restauración online delega la decisión de firma/catálogo y selección/ranking al propio Windows mediante PnPUtil; si PnPUtil responde éxito, el informe solo declara que la solicitud terminó, no que el driver haya quedado activo. El reinicio y la comprobación de errores PnP siguen en manos del técnico.

### 1.2 Instaladores EXE/MSI y utilidades OEM

Un `.exe` o `.msi` puede ser un contenedor/instalador del fabricante, no un paquete de controlador que Windows pueda importar directamente al Driver Store. Puede incluir:
- varios drivers INF;
- servicios auxiliares, filtros, extensiones y tareas programadas;
- paneles de control, telemetría y utilidades de administración;
- dependencias como Visual C++ Runtime, .NET o servicios OEM;
- firmware, actualizadores de BIOS/UEFI o herramientas de recuperación.

DISM no exporta esos instaladores. Tampoco se puede reconstruir de forma fiable el instalador original copiando el directorio de un programa instalado ni exportando su clave de desinstalación. El valor `UninstallString` es una orden para desinstalar, no una fuente de instalación.

Para conservarlos se necesitará un **catálogo de instaladores OEM** aparte. Debe registrar proveedor, modelo/serie de producto cuando corresponda, hardware IDs asociados, arquitectura, versiones mínimas/máximas de Windows, versión del paquete, URL/fuente oficial, fecha, hash, estado de firma, dependencias, tipo de interfaz (GUI/silent documentado), reinicio requerido y licencia/activación. El archivo se debe conservar cuando el usuario/técnico lo proporciona o se descarga del sitio oficial; no se debe buscar y ejecutar cualquier EXE que aparezca en el disco antiguo.

**Política de ejecución:** nunca inventar parámetros silenciosos, ejecutar instaladores desconocidos como administrador ni lanzar actualizadores de firmware como parte de una restauración masiva. Los instaladores interactivos se abren de uno en uno, muestran su procedencia y versión, y requieren confirmación del técnico. Un comando silencioso solo se habilita cuando el fabricante documenta exactamente los parámetros y el contexto de uso.

## 1.3 Inventario unificado de migración (primera integración)

Se añadió `soptraz windows-migration-inventory [--driver-bundle <carpeta-absoluta>] [--installer-directory <carpeta-local-absoluta>] [--json]`. El comando reúne en un único informe el inventario de aplicaciones Win32 registrado por Windows, los metadatos de un bundle INF existente (solo después de volver a verificar su manifiesto y cada SHA-256) y los candidatos de instaladores hallados en una carpeta elegida por el técnico.

Los instaladores no se asocian automáticamente con aplicaciones por coincidencia de nombre. La salida separa la cobertura de cada fuente, informa bundles ausentes o inválidos y conserva la advertencia de que la firma Authenticode no equivale a publicador esperado, licencia ni compatibilidad.

**Límite de esta entrega:** produce un inventario compuesto, no el bundle final de migración. No copia instaladores ni drivers, no exporta perfiles/datos/licencias y no ejecuta MSI/EXE/MSIX. Todos los elementos continúan `inventory_only`; la restauración requiere procedencia, identidad del publicador, licencia, dependencias, compatibilidad y aprobación explícita del técnico.

### 1.4 Plan de restauración verificado (primera integración)

El comando `soptraz windows-migration-plan --bundle <carpeta-absoluta> [--json]` se ejecuta en Windows/WinPE y vuelve a verificar el bundle completo antes de clasificarlo. Reabre el manifiesto con JSON estricto, valida las rutas y el árbol exacto, rechaza archivos/directorios extra y enlaces, y vuelve a leer tamaño y SHA-256 de cada artefacto.

El plan clasifica por separado:

- **Manifiesto INF:** evidencia de procedencia, no es un driver instalable.
- **Archivos INF/CAT/binarios:** quedan en revisión manual hasta validar firma/catálogo, publicador, Hardware IDs, arquitectura, build de Windows y ranking. Después se puede seleccionar un INF exacto con el comando de restauración offline existente.
- **Instaladores OEM/aplicaciones:** quedan bloqueados hasta revisar fabricante/publicador, licencia/activación, dependencias, versión y parámetros documentados. El plan nunca ejecuta EXE/MSI.
- **Datos elegidos:** requieren selección de destino, política de colisiones, ACL/ADS/reparse points y aprobación antes de cualquier copia.
- **Inventarios:** son referencia para comparar el Windows nuevo; no se instalan.

El informe declara `target_compatibility=not_assessed`, `execution_enabled=false`, `automatic_restore_enabled=false` y `mutations_applied=false`. Que el manifiesto esté firmado/validado o que un hash coincida demuestra integridad según la fuente disponible, no compatibilidad ni autorización para ejecutar. La PR añade el plan al menú guiado de WinPE como opción de solo lectura.

### 1.5 Captura explícita de archivos de usuario

La orden `soptraz windows-migration-capture` admite `--data-directory <carpeta-absoluta>` y una o más opciones `--select-data-file <ruta-relativa>`. La raíz se resuelve contra el mismo identificador físico verificado en el bundle INF de origen; la identidad se vuelve a comprobar después de copiar. Si el directorio está en otro disco, en almacenamiento virtual/RAID no resuelto o sobre una topología incompleta, la captura se bloquea. El destino sigue siendo otro disco físico independiente.

Solo se copian archivos regulares enumerados exactamente por el técnico. No se recorren carpetas, no se siguen enlaces/reparse points ni placeholders de nube, no se copian Alternate Data Streams y no se extraen hives, credenciales, claves de producto o licencias. Se admiten archivos vacíos. Cada archivo se lee en streaming, se calcula su tamaño y SHA-256, se vuelve a leer al copiar, se verifica la copia y se valida el bundle completo antes de publicarlo atómicamente.

El manifiesto marca `potentially_sensitive_user_data_included=true`: SOPTRAZ no analiza el contenido para detectar contraseñas, tokens, claves o datos sensibles. El técnico debe revisar la selección y tener autorización para transferir esos archivos. Se preservan contenido y ruta relativa, no ACL/SID, permisos originales, ADS, marcas de tiempo ni atributos. El plan de restauración sigue siendo de solo lectura y bloquea cada archivo hasta que exista selección de destino, política de colisiones y preservación de metadatos. Esta función **captura archivos seleccionados; todavía no los restaura** al Windows nuevo.

Ejemplo en PowerShell (las rutas relativas usan `/` para que el manifiesto sea portable):

    soptraz windows-migration-capture --driver-bundle "E:\SOPTRAZ\Drivers" --data-directory "C:\Users\Tecnico" --select-data-file "Documents/trabajo.txt" --select-data-file "Desktop/presupuesto.xlsx" --destination "F:\SOPTRAZ" --confirm --json

## 2. Flujo objetivo de reinstalación

El proceso se divide en fases con artefactos verificables y puntos de aprobación.

### Fase A — Captura antes de borrar Windows

1. Identificar equipo: fabricante/modelo, arquitectura, edición/build de Windows, firmware UEFI/BIOS, Secure Boot, TPM, controladoras de almacenamiento, GPU, red, audio, periféricos y dispositivos con error PnP.
2. Identificar discos/particiones, ESP y ubicación de BCD/WinRE; detectar BitLocker, RAID/VMD/Storage Spaces y volúmenes que no sean visibles.
3. Preguntar qué datos deben preservarse. El respaldo de drivers nunca sustituye la copia de Documentos/Escritorio/Descargas, perfiles, bases locales, claves de recuperación o datos de negocio.
4. Exportar los paquetes INF de terceros. Prioridad: storage/VMD/RAID/NVMe y red, porque esos controladores pueden ser necesarios para que WinPE o el Windows nuevo vean el disco y la red.
5. Registrar las aplicaciones instaladas y las fuentes/instaladores que el usuario quiera conservar. Una lista de aplicaciones no contiene el programa ni garantiza su licencia.
6. Generar un informe de «faltantes»: EXE/MSI originales no localizados, aplicaciones de Store/licencia, utilidades propietarias, firmware y paquetes que no se pudieron asociar con certeza.

### Fase B — Elegir destino de preservación

- **Otro disco físico:** respaldo recomendado. Una falla del disco fuente no debería destruir la copia.
- **Otra partición del mismo disco físico:** staging temporal permitido por `--destination-scope other-partition`, siempre que ya exista, esté montada, sea escribible y el backend demuestre extents exactos en una partición diferente. El manifiesto declara que comparte el disco y que el disco físico recibe escrituras. No es respaldo independiente.
- **Una sola partición y ningún espacio libre:** no hay un destino local distinto donde guardar una copia segura. Hay que usar un disco/SSD externo o crear espacio mediante una fase futura de reducción NTFS y creación de una nueva partición. No se debe reducir el volumen Windows ni crear/formatear nada de forma implícita durante una operación de backup.

La preparación para una sola partición será: consultar el tamaño mínimo admitido por el filesystem, calcular el objetivo con margen, validar BitLocker/salud/errores y espacio requerido, revisar el layout completo y el backup externo, mostrar un diff, pedir autorización, ejecutar la reducción y releer la tabla de particiones. Windows expone `Get-PartitionSupportedSize` para consultar límites de tamaño y `Resize-Partition` para cambiar el tamaño de la partición y el filesystem; WinPE necesita los componentes de Storage adecuados para administrar almacenamiento. SOPTRAZ aún no implementa esa transacción. [Get-PartitionSupportedSize](https://learn.microsoft.com/en-us/powershell/module/storage/get-partitionsupportedsize) · [Resize-Partition](https://learn.microsoft.com/en-us/powershell/module/storage/resize-partition) · [WinPE optional components](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-add-packages--optional-components-reference).

### Fase C — Instalar Windows

1. Arrancar el medio SOPTRAZ/Windows en el mismo modo de firmware con el que se debe instalar.
2. Cargar drivers firmados de storage en WinPE si el NVMe está detrás de VMD/RAID o el disco no aparece. No cambiar AHCI/RAID/VMD en firmware a ciegas.
3. Comprobar la identidad del disco de destino. No seleccionar por «Disco 0» ni por letra de unidad.
4. Presentar las particiones y la operación exacta. Preservar ESP, MSR, WinRE, OEM y cualquier partición desconocida hasta demostrar su función.
5. Instalar desde una imagen Windows oficial y validada, con edición, arquitectura, idioma y build correctos; evitar mezclar una imagen de instalación con un driver pack incompatible.
6. Si el paquete de storage necesario para arrancar el sistema no está incluido en Windows, inyectarlo en la imagen offline antes del primer arranque.

### Fase D — Primera restauración de drivers

Debe haber dos rutas separadas:

**Ruta offline, desde WinPE:** se incorporó el comando `windows-driver-restore-offline --select <ID> --bundle <carpeta> --package <ruta-INF> --confirm`. Reenumera y revalida Windows, rechaza el volumen del entorno actualmente iniciado, verifica manifiesto y SHA-256 de todos los archivos, y exige el bundle en otro disco físico (por defecto) o en otra partición verificada del mismo disco. Ejecuta DISM `/Image:<Volume-GUID> /Add-Driver /Driver:<INF exacto>`. No usa `/ForceUnsigned`, `/Recurse` ni reinicia. El informe solo confirma la solicitud de servicing de DISM; no confirma activación PnP, compatibilidad ni primer arranque. La CI y las pruebas reales en WinPE siguen pendientes.

**Ruta online, desde Windows recién instalado:** el primer comando ya añadido a la rama es `soptraz windows-driver-restore --bundle <carpeta> --package <ruta-INF> --confirm`. Verifica manifiesto, listado íntegro de archivos y SHA-256; exige un solo INF con metadatos parseados y CAT declarado presente; pide aprobación y llama a PnPUtil con `/add-driver <INF> /install`. Requiere ejecutar SOPTRAZ con privilegios suficientes. No usa comodines, `/forceunsigned` ni `/reboot`. Windows aplica su política de catálogo/firma y ranking. El informe no confirma estado operativo del dispositivo; el técnico revisa Administrador de dispositivos, eventos y reinicio posterior. La CI y el laboratorio real todavía están pendientes.

Los dos caminos deben entregar un resultado por paquete: agregado, instalado en dispositivo coincidente, ya presente/mejor ranking, rechazado por política/firma, incompatible, requiere reinicio o falló. Nunca se informa «restaurado» si solo se copió el archivo.

### Fase E — OEM installers y aplicaciones

1. Comparar el inventario anterior con el Windows nuevo.
2. Clasificar cada entrada: INF ya restaurable, instalador OEM firmado, aplicación Win32 MSI/EXE, paquete MSIX/Store, aplicación portable, componente Windows, driver in-box, firmware o desconocido.
3. Buscar primero el paquete oficial para el hardware/modelo y Windows nuevo. Mostrar fabricante, URL, hash, firma, versión y fecha; descargar a un staging y verificar antes de ejecutar.
4. Instalar utilidades OEM únicamente cuando sean necesarias (por ejemplo, teclas Fn, gestión térmica, docking, audio enhancement, touchpad); no reinstalar bloatware por defecto.
5. Aplicaciones de Store o vinculadas a cuenta/licencia se reinstalan desde su canal autorizado. SOPTRAZ puede conservar el identificador y estado, pero no copiar una licencia digital o una app protegida como si fuese portable.
6. Restaurar perfiles y configuraciones selectivas con consentimiento: no copiar indiscriminadamente todo AppData, servicios, tareas, claves de Registro o credenciales desde el Windows viejo.

## 3. Formato objetivo del paquete de migración

El bundle será un directorio/archivo con manifiesto versionado y SHA-256 por artefacto, reutilizando el catálogo de procedencia y el verificador de confianza del proyecto. No ejecutará comandos aportados por el propio bundle.

Estructura lógica prevista:

```text
SOPTRAZ-Migration/
  manifest.json
  hardware/
    inventory.json
    devices.json
    storage-topology.json
  drivers/
    inf/
    catalog/
  oem-installers/
    vendor/model/
  applications/
    inventory.json
    installers/
    sources.json
  user-data/
    selection-manifest.json
  reports/
    preflight.json
    restore-plan.json
    restore-results.json
```

Cada artefacto tendrá procedencia y hash. Los paths deben ser relativos, no permitir traversal ni links; el parser debe rechazar claves JSON duplicadas/campos desconocidos donde corresponda. Los comandos de ejecución no se serializan como strings arbitrarios: SOPTRAZ elige wrappers allowlisted para DISM/PnPUtil/MSI según una política y parámetros tipados. Las credenciales BitLocker, contraseñas, tokens y claves privadas no se incluyen.


### 3.1 Contrato estricto del manifiesto unificado (base M5.1)

Se añadió `internal/modules/windowsmigration/bundle_manifest.go` como contrato portable para el futuro paquete `soptraz-migration.json`:

- Esquema versionado `1.0.0`, estado `sealed`, artefactos tipados (archivos INF, instaladores OEM/aplicaciones, datos elegidos por el técnico e informes).
- Cada artefacto contiene una ruta relativa, tamaño, SHA-256 canónico e identificador determinista derivado de categoría/ruta/tamaño/hash. Ese identificador sirve para referenciar una selección; **no es una firma ni autentica al proveedor**. El estado `sealed` es solo un marcador de ciclo de vida: el manifiesto todavía no tiene firma digital ni protección contra sustitución de manifiesto y archivos.
- La validación limita el manifiesto a 32 MiB, 20.000 artefactos, 8 GiB por archivo y 20 GiB acumulados. Rechaza rutas absolutas, traversal, separadores Windows, letras de unidad, Alternate Data Streams, nombres reservados de Windows, componentes con punto/espacio final, caracteres de control/formato, duplicados sin distinguir mayúsculas y colisiones archivo/directorio.
- Contrasta categoría con procedencia declarada. Los drivers quedan como `not_checked` en firma; los instaladores mantienen su resultado de firma y la revisión de licencia separada; los datos personales solo entran en categoría de selección explícita.
- `DecodeMigrationBundleManifest` reutiliza `strictjson`: rechaza UTF-8 inválido, claves JSON duplicadas, sustitutos UTF-16 huérfanos, campos desconocidos, documentos excesivos y contenido JSON adicional.
- El manifiesto sellado debe declarar que la copia finalizó, pero mantiene `restore_readiness=inventory_only`; ejecución, restauración automática y mutaciones deben permanecer desactivadas. `secrets_included=false` es una declaración de la transacción, **no un escáner de secretos**: la selección y el escritor deberán excluir explícitamente almacenes de credenciales, claves, perfiles de autenticación y material protegido; nunca se debe prometer que un hash detecta secretos.

**Límite de M5.1/M5.2:** el manifiesto por sí solo no es una firma ni autentica su contenido. M5.3 agrega la copia transaccional para el bundle INF ya existente y los instaladores que el técnico seleccione expresamente. El escritor no exporta todavía perfiles, carpetas personales, credenciales ni todas las aplicaciones; tampoco resuelve licencias, dependencias o compatibilidad. El paquete sigue `inventory_only`, no ejecuta ni instala nada y no es una imagen completa del equipo.

Se añadió además `VerifyMigrationBundleArtifactReader`: una primitiva portable que verifica un flujo en bloques de 128 KiB, compara tamaño exacto y SHA-256, detecta streams cortos/largos o bloqueados sin progreso y honra la cancelación entre lecturas. Puede reutilizarse para verificar el handle de origen y releer el archivo de destino; no escribe ni crea archivos por sí misma.\n\nEl escritor de M5.3 trabaja en un directorio temporal nuevo del disco externo verificado; abrir cada origen de forma segura y mantener su identidad, copiar desde el handle inspeccionado, recalcular el hash mientras escribe, volver a leer el destino y comparar tamaño/hash, y solo después escribir el manifiesto final y sellar/renombrar el bundle. Cualquier cancelación, cambio de identidad, enlace/reparse point, falta de espacio o discrepancia debe abortar y limpiar el staging incompleto. No se aceptan comandos aportados por el bundle ni se ejecutan instaladores durante la captura.



### 3.2 Captura transaccional del bundle (M5.3)

Se incorpora el comando:

```text
soptraz windows-migration-capture --driver-bundle <bundle-INF-absoluto> --destination <carpeta-en-otro-disco> --confirm [--installer-directory <carpeta>] [--select-oem-installer <archivo>]... [--select-app-installer <archivo>]... [--json]
```

- El bundle INF de origen se vuelve a verificar con `windowsdrivers.VerifyBackupBundle`: manifiesto estricto, listado íntegro y SHA-256 de cada archivo. No se acepta un objeto de bundle aportado por el llamador.
- La carpeta destino se correlaciona con identidades físicas estables de `diskinventory`. Se exige que ningún medio destino coincida con el disco fuente y que el conjunto de fingerprints destino permanezca idéntico en las inspecciones anteriores, durante y después de la publicación. Solo se acepta `other-disk`; otra partición del mismo disco no se presenta como respaldo independiente.
- El espacio libre se consulta antes de crear staging y se reserva un margen fijo de 64 MiB además de los bytes estimados de artefactos y manifiesto. El destino debe ser un directorio local existente y ordinario.
- Se crea un directorio temporal nuevo. Cada archivo se abre desde un handle seguro, se copia en streaming mientras se calcula el SHA-256, se hace `Sync`, se cierra y se vuelve a abrir desde el destino para comparar tamaño y hash. La copia falla cerrada ante cambio de contenido, lectura/escritura corta, reparse point, placeholder cloud/offline, falta de espacio, cancelación o cambio de identidad física.
- El manifiesto principal se escribe al final, después de las copias verificadas. Se vuelve a recorrer el bundle para rechazar archivos no listados, directorios inesperados, rutas duplicadas, enlaces y cambios de bytes. La publicación usa un rename atómico sin reemplazar un paquete existente; luego se vuelve a verificar el paquete final.
- Si la operación falla, intenta retirar el staging. Si la limpieza también falla, el informe queda `cleanup_required` e informa la carpeta que el técnico debe revisar; no oculta residuos parciales.
- El paquete incluye el manifiesto original del backup de drivers y sus archivos INF, además de los instaladores OEM/aplicación que el técnico eligió por nombre desde una carpeta inspeccionada. La selección no se infiere por coincidencia del nombre de la aplicación.
- En Windows, el adaptador abre archivos con handles que rechazan reparse points/archivos offline y bloquean escrituras/borrados concurrentes al leer el origen; crea archivos destino de forma exclusiva y usa escrituras durables y rename con write-through. En Linux/macOS el adaptador nativo permanece explícitamente `unsupported` hasta incorporar y probar sus primitivas de descriptor/volumen equivalentes; el núcleo, el esquema y las pruebas son portables.

**No debe confundirse “capturado” con “listo para reinstalar”:** se conservan hashes, procedencia y estado Authenticode observado para instaladores; los INF siguen sin verificación independiente de firma CAT ni compatibilidad de hardware. Licencias, dependencias, publicador esperado y validez para el Windows destino siguen pendientes. No se copian datos personales ni perfiles, no se extraen claves/licencias, y ninguna aplicación/driver se ejecuta o restaura. El manifiesto exige `restore_readiness=inventory_only`, `execution_enabled=false` y `automatic_restore_enabled=false`.

## 4. Menú extendido de SOPTRAZ en Windows

El menú instalado no será un clon de MiniOS ni una colección de scripts sueltos. Será un lanzador propio, pequeño y consistente, que abre los mismos módulos del motor Go usados por la CLI, Toolbox Desktop y WinPE.

Grupos previstos:

1. **Diagnóstico rápido:** estado del PC, temperaturas/sensores disponibles, batería, almacenamiento, SMART, memoria, GPU, eventos y errores PnP.
2. **Reparación guiada:** Windows Update, archivos de sistema, servicios, arranque, drivers, red, impresión y almacenamiento. Cada acción muestra riesgo, prechecks, impacto, aprobación y resultado.
3. **Drivers y OEM:** inventario, backups, staging, catálogo oficial por fabricante/modelo, validación y restauración aprobada.
4. **Aplicaciones y continuidad:** inventario, instaladores oficiales, licencias que requieren reautenticación, datos y perfiles seleccionados.
5. **Rendimiento:** mediciones reproducibles de CPU, memoria, GPU, almacenamiento y red; comparación antes/después, no «optimizadores mágicos».
6. **Herramientas del técnico:** logs, reportes, expediente Field Rescue, exportación, red, identidades/accesos y utilidades verificadas.

Debe haber modo Técnico (controles avanzados y auditoría) y modo Usuario (acciones guiadas, nombres comprensibles y sin operaciones destructivas). Ningún módulo se duplica: CLI, entorno arrancable, Desktop y menú extendido invocan el mismo caso de uso con adaptadores de plataforma.

## 5. Pruebas y entregas que todavía faltan

| Etapa | Entrega necesaria | Condición para considerarla terminada |
|---|---|---|
| M1 — Backup actual endurecido | INF export, hashes, destino, revalidación | CI completa; corpus real de varios fabricantes y WinPE x64/ARM64 |
| M2 — Restauración INF offline | Primera ruta DISM Add-Driver por INF exacto, bundle verificado, destino revalidado y aprobación | CI completa; pruebas WinPE reales, paquetes de varios fabricantes, arquitectura/build, logs, recuperación y primer boot |
| M3 — Restauración INF online | Primer comando PnPUtil por INF exacto, con bundle/hash verificado, aprobación y sin reboot automático | CI completa; laboratorio con firmas rechazadas, ranking inferior, reinicio requerido, dispositivos duplicados y verificación post-boot |
| M4 — OEM installers | catálogo y adquisición desde canales oficiales | Authenticode, modelo, versión/OS, licencia, dependencias y consentimiento |
| M5 — Inventario de aplicaciones | Inventario Win32 del registro y candidatos de instaladores con hash/estado de firma | Primera integración compuesta disponible; siguen pendientes MSIX/Store, portables, dependencias y asociación segura de instaladores |
| M5.1 — Contrato del bundle unificado | Manifiesto tipado, hash por artefacto, ruta segura y decoder JSON estricto | Validador portable; exige origen y destino físico identificados; no autentica el manifiesto por firma digital |
| M5.2 — Verificación streaming | Comprobar tamaño y SHA-256 de un `io.Reader` en bloques acotados con cancelación | Primitiva portable y tests disponibles |
| M5.3 — Captura transaccional | Copiar INF verificados y solo instaladores seleccionados a staging en otro disco físico; relectura/hash y publicación atómica | Escritor Windows/WinPE integrado; pendiente laboratorio con medios físicos, datos/perfiles y restauración posterior |
| M6 — Datos y perfiles | selección de carpetas/datos con verificación | backup probado en otro medio; exclusiones y restauración selectiva |
| M7 — Reducción/particionado | consulta de reducibilidad y transacción NTFS/GPT | simulación, protección de energía, recovery journal y pruebas de laboratorio |
| M8 — Windows Setup | instalar imagen oficial y aplicar drivers preboot | UEFI/GPT, BitLocker, VMD/RAID/NVMe, Secure Boot, recuperación |
| M9 — USB WinPE propio | preparador, BOOT/DATA, GUI, conectividad y runtime | USB real, firma, licencias ADK, x64 y ARM64 |
| M10 — Menú Windows | launcher integrado y actualizable | firma, permisos, desinstalación, actualizaciones y políticas de usuario/técnico |
| M11 — Benchmarks | suites reproducibles, hardware y thermal | validación de unidades sanas, límites térmicos y no escribir sobre discos sospechosos |

## 6. Reglas que impiden una reinstalación peligrosa

- No empezar una reinstalación mientras el backup de datos requerido no se haya completado y verificado en un medio independiente.
- No interpretar un driver almacenado como compatible hasta comprobar el hardware y la política de firma en el Windows destino.
- No ejecutar paquetes de firmware como una tarea normal de restauración.
- No asumir que el nombre de fabricante/modelo identifica una revisión de hardware suficiente.
- No borrar particiones EFI/Recovery/OEM desconocidas ni modificar NVRAM sin un grafo de arranque comprobado.
- No borrar el bundle hasta haber validado el primer arranque, los dispositivos esenciales, aplicaciones críticas y datos.
- Registrar cada operación, aprobación, hash, herramienta/versión, resultado y reinicio requerido; no registrar claves ni secretos.

## 7. Fuentes oficiales

- [DISM Driver Servicing](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/dism-driver-servicing-command-line-options-s14)
- [PnPUtil command syntax](https://learn.microsoft.com/en-us/windows-hardware/drivers/devtest/pnputil-command-syntax)
- [PnPUtil examples](https://learn.microsoft.com/en-us/windows-hardware/drivers/devtest/pnputil-examples)
- [WinPE overview](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-intro/)
- [WinPE mount and customize](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-mount-and-customize)
- [WinPE optional components](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/winpe-add-packages--optional-components-reference)
- [Get-PartitionSupportedSize](https://learn.microsoft.com/en-us/powershell/module/storage/get-partitionsupportedsize)
- [Resize-Partition](https://learn.microsoft.com/en-us/powershell/module/storage/resize-partition)
