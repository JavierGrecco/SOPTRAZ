# Continuidad de equipo antes de reinstalar Windows

**Estado:** diseño de producto; primer componente de topología del Windows activo implementado en la rama del PR #142. La captura de drivers, el manifiesto Continuity Pack y la restauración guiada siguen pendientes. No existe todavía un comando que genere el paquete completo.

## Objetivo

Antes de reparar, actualizar o reinstalar Windows, el técnico puede crear un **paquete de continuidad** que permita reconstruir lo importante después de la intervención: paquetes de controladores, inventario de hardware, catálogo de aplicaciones, instaladores seleccionados, datos del usuario y configuraciones que se hayan elegido explícitamente.

No es una imagen del sistema ni una copia ejecutable de Windows. Debe separar claramente:

1. **Paquetes instalables:** drivers INF, instaladores y paquetes de aplicaciones.
2. **Recetas de reinstalación:** identificadores de paquetes, versiones, fuentes y comandos generables.
3. **Datos y estado del usuario:** archivos/carpetas y configuraciones compatibles que el técnico selecciona.
4. **Evidencia de origen:** SO, edición/build, arquitectura, hardware detectado, versiones, hashes y limitaciones de cada exportación.

## Identificar el Windows activo y su disco físico

El primer componente nativo ya está implementado en `diskinventory` para Windows/WinPE:

1. `DiscoverRunningWindowsSystemVolumeRef` obtiene el directorio Windows con `GetWindowsDirectoryW`, resuelve el punto de montaje que lo contiene con `GetVolumePathNameW` y obtiene su Volume GUID con `GetVolumeNameForVolumeMountPointW`. No infiere el volumen a partir de una letra fija ni de la variable de entorno `SystemRoot`.
2. `InspectWindowsVolumeBackings` consulta `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS`, reenumera discos físicos y vuelve a inspeccionar sus tablas MBR/GPT. Solo se considera un extent correlacionado cuando coincide exactamente con una partición completa por huella estable y límites LBA.
3. `InspectRunningWindowsSystemDisk` y `EvaluateWindowsRunningSystemDisk` publican un estado `ready` solo si todas las extensiones del volumen activo están correlacionadas y pertenecen a una única huella física. En caso de extents parciales, identidad dudosa o varias unidades físicas, no ofrecen una huella fuente utilizable y bloquean el flujo de exportación de esta primera etapa.

**Límite importante:** identificar el volumen que contiene la carpeta Windows no identifica por sí solo la ESP, la partición de arranque/BCD, WinRE ni todos los medios de los que depende el arranque. Además, los handles de consulta se comparten y no demuestran exclusividad frente a escritores externos. Para borrar o reparticionar un disco completo habrá que resolver también esas dependencias y exigir un destino que no comparta ninguna de las huellas fuente. Este resolvedor no exporta drivers ni escribe en el disco.

## Controladores: dos escenarios nativos

### Windows operativo

PnPUtil forma parte de Windows. Para Windows 10 versión 1607 o posterior, la API de línea de comandos permite exportar los paquetes almacenados en el Driver Store:

```bat
pnputil /export-driver * X:\SOPTRAZ\Continuity\drivers
pnputil /enum-drivers /files
```

La primera orden exporta los paquetes de terceros incluidos en el Driver Store; la segunda puede producir un inventario ampliado de los archivos de paquetes en versiones compatibles de Windows 11. El comando `/enum-drivers` no lista los drivers inbox incluidos con la instalación de Windows. SOPTRAZ debe registrar esta limitación, y guardar la versión de Windows y la arquitectura del sistema de origen. No se debe vender el resultado como “todos los drivers del equipo” sin matices.

### Windows que no inicia, inspeccionado offline

Cuando Windows está dañado o no inicia, SOPTRAZ puede identificar la instalación offline y utilizar DISM contra la carpeta raíz de esa instalación:

```bat
DISM /Image:D:\ /Export-Driver /Destination:X:\SOPTRAZ\Continuity\drivers-offline
DISM /Image:D:\ /Get-Drivers /Format:Table
```

DISM permite exportar drivers de estilo INF desde una imagen online/offline. No exporta instaladores MSI/EXE ni reemplaza un paquete OEM de chipset/almacenamiento/red que no esté en el almacén. En una instalación limpia, Windows aportará sus controladores inbox; el paquete preservado cubre principalmente controladores de terceros.

### Restauración posterior

Tras instalar Windows, SOPTRAZ debe volver a enumerar el hardware y comparar Hardware IDs, compatibles, clase, proveedor, versión, arquitectura y firma del paquete. Solo después puede ofrecer agregar los paquetes al Driver Store:

```bat
pnputil /add-driver X:\SOPTRAZ\Continuity\drivers\*.inf /subdirs /install
```

Esto no fuerza un driver de menor ranking sobre uno de mayor prioridad. Por eso la herramienta no debe instalar indiscriminadamente el archivo más antiguo o exportado: clasifica coincidencia y compatibilidad, propone una selección y solicita aprobación. Los drivers críticos de almacenamiento/red deben tener una ruta especial de preinstalación o recuperación para no perder acceso al disco ni conectividad. Ante incompatibilidad, se debe preferir el driver OEM firmado, descargado del fabricante o del proveedor del dispositivo.

## Programas: inventariar y reconstruir, no copiar carpetas

Copiar `Program Files` no es un procedimiento de restauración confiable: muchos programas dependen de servicios, registro, runtimes, drivers, tareas, licencias y componentes instalados. El paquete debería crear tres vistas distintas:

- **Inventario detectado:** aplicaciones Win32 desde claves de desinstalación de 32/64 bits, aplicaciones MSIX/Appx disponibles para enumerar, nombre, versión, publisher, identificador y ruta de desinstalación si se puede consultar sin exponer datos personales.
- **Receta de paquetes:** `winget export --output apps.json --include-versions` cuando winget esté disponible. El JSON permite solicitar una reinstalación por paquete/versión, pero no contiene los instaladores. La herramienta puede advertir que no pudo hacer match de algunos productos y debe conservarlos en una lista “requiere instalador/manual”.
- **Almacén offline opcional:** instaladores descargados o aportados por el técnico, guardados con hash, firma Authenticode, URL/fuente, fecha y licencia/condición de uso. No descargar ni redistribuir software propietario sin permiso. No tratar un EXE hallado en el disco como seguro solo por existir.

La restauración instala primero los programas desde fuentes verificadas y luego restaura los datos/configuración compatibles. Winget puede ayudar con paquetes reconocidos, pero no garantiza que toda aplicación instalada sea exportable ni que una versión exacta siga disponible.

## Datos y configuraciones del usuario

USMT (User State Migration Tool) puede formar parte de la ruta avanzada de Windows cuando el ADK/USMT está disponible: ayuda a migrar cuentas, archivos, configuraciones del sistema y configuraciones de determinadas aplicaciones mediante reglas XML. No migra binarios de aplicaciones, DLL, ejecutables ni drivers; las aplicaciones destino deben instalarse, y la compatibilidad de versión importa para parte de la configuración.

El flujo básico de SOPTRAZ no debe depender obligatoriamente de USMT ni asumir que se encuentra en cada WinPE. Debe ofrecer una selección transparente de carpetas de usuario y datos concretos (Documentos, Escritorio, imágenes, proyectos, perfiles de aplicaciones admitidos) y distinguir los elementos no copiados. Archivos de sistema, caches, temporales, credenciales, secretos, bases de datos activas y carpetas completas de aplicaciones no deben incorporarse silenciosamente. La lista de exclusiones y todo elemento omitido deben aparecer en el manifiesto.

En versiones futuras puede integrarse USMT como adaptador opcional, manteniendo el motor común de manifiesto, hashes, verificación y reporte. También se deberá soportar restauración parcial: el técnico puede elegir recuperar datos sin instalar programas, o instalar drivers sin restaurar perfiles.

## Destino y seguridad del respaldo

La idea de guardarlo en otra partición del mismo disco es útil solo para un caso limitado: reinstalar/formatear exclusivamente la partición de Windows y conservar intactas las demás particiones. **No protege** frente a fallo físico del disco, borrado de toda la tabla, inicialización, reparticionado completo o error al seleccionar el disco. En cualquier intervención que pueda afectar al disco completo, el destino recomendado y exigido por la ruta de rescate es otro dispositivo físico. Si se permite excepcionalmente otra partición del mismo disco, la UI debe mostrar el riesgo, bloquear operaciones de disco completo y exigir confirmación explícita.

Antes de escribir el paquete, SOPTRAZ debe revalidar la identidad física del destino, el espacio libre, sistema de archivos, permisos y que el destino no sea una partición/volumen de origen ni dependa de la misma cadena de almacenamiento. El paquete debe:
- incluir manifiesto versionado y hashes SHA-256 por archivo y global;
- usar creación exclusiva, no sobrescribir respaldos anteriores;
- verificar read-back, tamaño, hashes y que la enumeración de origen no haya cambiado durante el proceso;
- ofrecer cifrado opcional de los datos de usuario, con clave controlada por el técnico y sin guardarla junto al paquete;
- indicar expresamente lo que no se pudo preservar.

## Flujo de trabajo propuesto

1. **Preflight:** identificar Windows online/offline, edición, build, arquitectura, espacio, BitLocker/estado de volumen y hardware; no empezar exportación si origen/destino son ambiguos.
2. **Seleccionar alcance:** “drivers”, “aplicaciones”, “datos/configuración” o un conjunto revisado. Mostrar tamaño estimado, requisitos, permisos y exclusiones.
3. **Capturar:** invocar PnPUtil o DISM según estado del sistema; capturar inventario de dispositivos y aplicaciones; reunir instaladores/estado de usuario solo con autorización.
4. **Verificar:** contar paquetes, validar INF/catálogos, comprobar firma/hash donde proceda, comparar origen antes/después y validar el contenido del archivo.
5. **Guardar:** escribir el paquete en otro disco físico preferentemente, crear manifiesto y verificar lectura posterior.
6. **Reinstalar:** instalar Windows primero, recuperar conectividad/almacenamiento si faltan drivers y después los paquetes de hardware compatibles.
7. **Restaurar:** instalar aplicaciones desde fuentes conocidas; restaurar configuración de aplicaciones compatibles; finalmente devolver los datos seleccionados.
8. **Postflight:** comparar hardware sin drivers, errores PnP, aplicaciones restauradas, archivos y estado de verificación; generar reporte técnico con pendientes.

## Estructura de paquete propuesta

```text
SOPTRAZ-Continuity-<fingerprint>/
  manifest.json
  hardware/
    device-inventory.json
    os-origin.json
  drivers/
    pnputil-export/...
    dism-offline-export/...
    package-index.json
  applications/
    installed-apps.json
    winget-export.json
    installers/...
  user-state/
    selected-paths.json
    files/...
    migration-report.json
  verification/
    files.sha256
    signatures.json
    warnings.json
```

Los directorios son lógicos: cada paquete registra el origen real (PnPUtil, DISM, winget, USMT, copia seleccionada), estado, timestamp, versión, tamaño y hashes. No se asume que todas las carpetas existirán en todos los casos.

## Integración en SOPTRAZ

El módulo `diskinventory` ya aporta la correlación del Windows activo a una única huella física cuando es concluyente. La siguiente entrega debe conectar esa identidad al preflight del destino, exigir un medio independiente y recién entonces invocar PnPUtil o DISM. El módulo `continuitypack` propuesto debe reunir el manifiesto, hashes, colectores y verificador sin habilitar escritura sobre discos de origen.

Se propone un módulo `continuitypack` en Go con:
- modelo de manifiesto portable y versionado;
- colectores nativos Windows online/offline separados de la lógica de empaquetado;
- ejecutores explícitos para PnPUtil, DISM y (opcional) USMT, con rutas absolutas conocidas, argumentos fijos, tiempo límite, salida acotada y sin shell libre;
- lectura de inventario de apps y adaptador winget por JSON;
- verificador común de hashes/firmas/archivos y destino;
- flujo de restauración selectivo con comparación de hardware y aprobación humana;
- CLI y Toolbox compartiendo casos de uso; sin lógica duplicada ni restauración automática por IA.

La primera entrega recomendable es **solo exportar e inventariar** desde Windows operativo. Luego se agrega exportación DISM offline desde WinPE, y finalmente la restauración guiada de drivers. Aplicaciones, USMT y archivos personales van en fases separadas, porque tienen riesgos y reglas de compatibilidad distintos. Linux/macOS necesitarán adaptadores propios; PnPUtil, DISM, winget y USMT son específicos de Windows.

## Fuentes oficiales

- [PnPUtil: sintaxis y comandos](https://learn.microsoft.com/es-es/windows-hardware/drivers/devtest/pnputil-command-syntax)
- [PnPUtil: alcance de paquetes de terceros e inbox](https://learn.microsoft.com/windows-hardware/drivers/devtest/pnputil)
- [DISM: mantenimiento y exportación de drivers INF online/offline](https://learn.microsoft.com/es-es/windows-hardware/manufacture/desktop/dism-driver-servicing-command-line-options-s14?view=windows-11)
- [winget export](https://learn.microsoft.com/en-us/windows/package-manager/winget/export)
- [USMT overview](https://learn.microsoft.com/windows/deployment/usmt/usmt-overview)
- [What does USMT migrate](https://learn.microsoft.com/windows/deployment/usmt/usmt-what-does-usmt-migrate)
