# Windows — inventario y migración de aplicaciones

**Primera etapa:** inventario del registro de aplicaciones, solo lectura.  
**Segunda etapa:** inspección de instaladores que el técnico seleccione explícitamente, solo lectura.

## Inventario instalado

`soptraz windows-software-inventory [--json]` enumera entradas de desinstalación registradas en HKLM y HKCU, en las vistas de 32 y 64 bits cuando están disponibles. Solo recoge nombre, versión, publicador, alcance y una indicación limitada del valor `WindowsInstaller`.

No utiliza `Win32_Product`, que puede iniciar comprobaciones o reconfiguraciones de Windows Installer. No lee comandos de desinstalación ni rutas, no consulta claves de producto y no copia nada. Cada fila queda `inventory_only`; no indica que una aplicación pueda reinstalarse.

## Candidatos de instaladores locales

`soptraz windows-installer-candidates --directory <carpeta-local-absoluta> [--json]` inspecciona solo el primer nivel de la carpeta elegida. Reconoce MSI, MSP, EXE, MSIX, MSIXBundle, Appx, AppxBundle, CAB, MSU y ZIP. Calcula SHA-256 de cada archivo regular, con límites por cantidad, tamaño individual y volumen total. Rechaza enlaces simbólicos, directorios, rutas UNC, unidades de red y archivos marcados como reparse/offline/cloud-recall.

El informe muestra únicamente nombre, extensión, tipo aproximado, tamaño y hash. No publica la ruta fuente, no recorre subcarpetas, no copia ni ejecuta instaladores y no activa descargas/hidratación de archivos cloud. El escaneo tampoco autentica Authenticode, firma MSIX, publisher o licencia. Por ello cada candidato permanece `signature_status=not_checked`, `license_status=not_reviewed` y `restore_readiness=inventory_only`.

## Clasificación para el bundle posterior

| Familia | Qué se debe preservar | Límite |
|---|---|---|
| MSI | Instalador original `.msi`, parches `.msp` requeridos, versión, arquitectura, publicador, hash, firma y parámetros documentados. | La caché `C:\Windows\Installer` no es un backup exportable completo. |
| EXE/bootstrapper | Archivo oficial exacto, hash, firma Authenticode, versión, arquitectura y recibo de procedencia. | La extensión EXE no demuestra identidad de proveedor ni seguridad. |
| MSIX/Appx/Store | Paquete firmado, frameworks/dependencias exactas, arquitectura, publicador y requisitos/licencia. | Copiar WindowsApps no transfiere necesariamente una licencia de Store. |
| Portable | Directorio completo bajo raíz aprobada, hash de cada archivo y configuración exportada. | Puede depender de servicios, drivers, COM, registro o licencias ligadas al equipo. |
| OEM | Instaladores oficiales y versiones compatibles con el modelo. Drivers INF quedan en el bundle independiente. | Utilidades de BIOS/firmware no se ejecutan automáticamente. |

## Contrato del futuro bundle

Cada elemento migrable separará identidad, procedencia, hash/firma, licencia, dependencias, configuración exportable y restauración. No se almacenarán claves ni tokens. El manifiesto se vinculará al inventario y al catálogo autenticado TUF. Los instaladores permanecerán como assets locales fuera de Git; su ejecución seguirá bloqueada hasta cerrar M1.4, M1.5, Issue #121 y la revisión específica de cada paquete.

## Secuencia

1. Inventario Windows read-only.
2. Hash de instaladores locales seleccionados (esta entrega).
3. Validación Authenticode/MSIX, publisher y procedencia por formato.
4. Bundle versionado que una inventario, backup INF y assets verificados.
5. Adaptadores MSIX/Appx y aplicaciones portables con dependencias.
6. Restauración asistida por aplicación, aprobación individual y verificación posterior.

**Límite actual:** ninguna de estas etapas crea todavía un backup completo de programas. La segunda etapa solo genera un inventario de candidatos y hashes; no copia, instala ni restaura.
